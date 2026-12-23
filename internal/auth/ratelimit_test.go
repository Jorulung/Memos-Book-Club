package auth

import (
	"testing"
	"time"
)

func TestLimiter_BlocksAfterFiveFailures(t *testing.T) {
	l := NewLoginLimiter(5, 15*time.Minute, 60)
	now := time.Now()
	l.now = func() time.Time { return now }

	for i := 0; i < 5; i++ {
		if !l.AllowUser("alice") {
			t.Fatalf("attempt %d should be allowed", i)
		}
		l.RecordFailure("alice")
	}
	if l.AllowUser("alice") {
		t.Fatal("6th attempt should be blocked")
	}
	if d := l.RetryAfter("alice"); d <= 0 || d > 15*time.Minute {
		t.Errorf("RetryAfter = %v", d)
	}
}

func TestLimiter_WindowSlides(t *testing.T) {
	l := NewLoginLimiter(2, time.Minute, 60)
	now := time.Now()
	l.now = func() time.Time { return now }

	l.RecordFailure("alice")
	l.RecordFailure("alice")
	if l.AllowUser("alice") {
		t.Fatal("should be blocked")
	}
	now = now.Add(61 * time.Second)
	if !l.AllowUser("alice") {
		t.Fatal("should be allowed again after window")
	}
}

func TestLimiter_ClearOnSuccess(t *testing.T) {
	l := NewLoginLimiter(5, 15*time.Minute, 60)
	l.RecordFailure("alice")
	l.RecordFailure("alice")
	l.ClearUser("alice")
	if !l.AllowUser("alice") {
		t.Fatal("should be allowed after clear")
	}
}

func TestLimiter_GlobalBackstop(t *testing.T) {
	l := NewLoginLimiter(100, time.Minute, 3)
	for i := 0; i < 3; i++ {
		if !l.AllowGlobal() {
			t.Fatalf("global attempt %d should be allowed", i)
		}
		l.RecordGlobal()
	}
	if l.AllowGlobal() {
		t.Fatal("global backstop should block")
	}
}
