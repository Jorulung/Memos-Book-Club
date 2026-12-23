package auth

import (
	"sync"
	"time"
)

// LoginLimiter enforces two limits:
//   - per-username: max `perUser` failed attempts in `window`
//   - global: max `globalLimit` requests per minute across all auth attempts
type LoginLimiter struct {
	mu           sync.Mutex
	perUser      int
	window       time.Duration
	globalLimit  int
	globalWindow time.Duration

	userFailures map[string][]time.Time
	global       []time.Time

	now func() time.Time
}

func NewLoginLimiter(perUser int, window time.Duration, globalLimit int) *LoginLimiter {
	return &LoginLimiter{
		perUser:      perUser,
		window:       window,
		globalLimit:  globalLimit,
		globalWindow: time.Minute,
		userFailures: make(map[string][]time.Time),
		global:       nil,
		now:          time.Now,
	}
}

// AllowUser returns true if the username is allowed to attempt login.
// It does NOT record a failure; call RecordFailure on failed attempts.
func (l *LoginLimiter) AllowUser(username string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneUser(username)
	return len(l.userFailures[username]) < l.perUser
}

// RecordFailure records a failed attempt for the given username.
func (l *LoginLimiter) RecordFailure(username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.userFailures[username] = append(l.userFailures[username], now)
	l.pruneUser(username)
}

// ReserveUser checks the per-username limit and counts the attempt in one step,
// so parallel requests cannot all pass the check. Call ClearUser on success or
// ReleaseUser if the attempt never tested the credentials.
func (l *LoginLimiter) ReserveUser(username string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneUser(username)
	if len(l.userFailures[username]) >= l.perUser {
		return false
	}
	l.userFailures[username] = append(l.userFailures[username], l.now())
	return true
}

// ReleaseUser undoes one ReserveUser.
func (l *LoginLimiter) ReleaseUser(username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.userFailures[username]; len(a) > 0 {
		l.userFailures[username] = a[:len(a)-1]
	}
	l.pruneUser(username)
}

// ReserveGlobal checks and records a request against the global backstop.
func (l *LoginLimiter) ReserveGlobal() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneGlobal()
	if len(l.global) >= l.globalLimit {
		return false
	}
	l.global = append(l.global, l.now())
	return true
}

// ClearUser resets the failure counter for a username on successful auth.
func (l *LoginLimiter) ClearUser(username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.userFailures, username)
}

// AllowGlobal returns true if the global backstop allows this request.
func (l *LoginLimiter) AllowGlobal() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneGlobal()
	return len(l.global) < l.globalLimit
}

// RecordGlobal records a request against the global backstop.
func (l *LoginLimiter) RecordGlobal() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.global = append(l.global, l.now())
	l.pruneGlobal()
}

// RetryAfter returns the duration until the user may attempt again.
func (l *LoginLimiter) RetryAfter(username string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneUser(username)
	attempts := l.userFailures[username]
	if len(attempts) < l.perUser {
		return 0
	}
	oldest := attempts[0]
	return oldest.Add(l.window).Sub(l.now())
}

func (l *LoginLimiter) pruneUser(username string) {
	cutoff := l.now().Add(-l.window)
	attempts := l.userFailures[username]
	n := 0
	for _, t := range attempts {
		if t.After(cutoff) {
			attempts[n] = t
			n++
		}
	}
	attempts = attempts[:n]
	if len(attempts) == 0 {
		delete(l.userFailures, username)
	} else {
		l.userFailures[username] = attempts
	}
}

func (l *LoginLimiter) pruneGlobal() {
	cutoff := l.now().Add(-l.globalWindow)
	n := 0
	for _, t := range l.global {
		if t.After(cutoff) {
			l.global[n] = t
			n++
		}
	}
	l.global = l.global[:n]
}
