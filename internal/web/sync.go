package web

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"memos-book-club/internal/books"
	"memos-book-club/internal/memos"
	"memos-book-club/internal/store"
)

// lock serialises changes to one user's books between requests and the
// background sync.
func (s *Server) lock(userID int64) func() {
	m, _ := s.locks.LoadOrStore(userID, &sync.Mutex{})
	m.(*sync.Mutex).Lock()
	return m.(*sync.Mutex).Unlock
}

func newMemoID() string {
	id := make([]byte, 16)
	crand.Read(id)
	return hex.EncodeToString(id)
}

func statusOf(err error) int {
	if errors.Is(err, memos.ErrUnauthorized) {
		return http.StatusUnauthorized
	}
	var e *memos.ErrStatus
	if errors.As(err, &e) {
		return e.Code
	}
	return 0
}

// syncBook pulls, merges and pushes one book. The caller holds the user's lock.
// Only a rejected token is returned as an error worth stopping for.
func (s *Server) syncBook(ctx context.Context, user *store.User, token string, id int64) error {
	b, err := s.store.GetBook(ctx, user.ID, id)
	if err != nil {
		return err
	}
	conflicts, err := s.reconcile(ctx, user, token, &b)
	if err != nil {
		switch statusOf(err) {
		case http.StatusForbidden:
			b.SyncState = "no access: check you are still a member of the space"
		case http.StatusRequestEntityTooLarge:
			b.SyncState = "too long for Memos: shorten the notes"
		default:
			b.SyncState = "pending"
		}
		s.logger.Warn("memo sync failed", "user", user.ID, "book", b.ID, "status", statusOf(err))
	}
	if e := s.store.SaveSync(ctx, user.ID, b, conflicts); e != nil {
		return e
	}
	s.queueList(user.ID)
	if statusOf(err) == http.StatusUnauthorized {
		return err
	}
	return nil
}

func (s *Server) reconcile(ctx context.Context, user *store.User, token string, b *books.Book) ([]books.Conflict, error) {
	name := b.MemoName
	if name == "" {
		name = "memos/" + b.MemoID
	}
	remote, err := s.memosFor(user).GetMemo(ctx, token, name)
	if statusOf(err) == http.StatusNotFound {
		if b.MemoName != "" {
			b.SyncState = "deleted in Memos"
			return nil, nil
		}
		if user.Space == "" {
			b.SyncState = "pending"
			return nil, nil
		}
		content := books.Memo(*b)
		m, err := s.memosFor(user).CreateMemo(ctx, token, b.MemoID, content, user.Visibility, user.Space)
		if err != nil {
			return nil, err
		}
		b.MemoName, b.SyncedContent, b.SyncState = m.Name, content, "synced"
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if b.MemoName == "" { // created earlier, but the reply was lost
		b.MemoName, b.SyncedContent = name, remote.Content
	}
	base, err := books.Parse(b.SyncedContent, nil)
	if err != nil {
		return nil, err
	}
	theirs, err := books.Parse(remote.Content, base)
	if err != nil {
		b.SyncState = "fix the memo: " + err.Error()
		return nil, nil
	}
	merged, conflicts := books.Merge(base, b.Fields(), theirs)
	if err := merged.Validate(); err != nil {
		b.SyncState = "fix the memo or book: " + err.Error()
		return nil, nil
	}
	b.Apply(merged)
	if len(conflicts) > 0 {
		// Advance the base for settled fields only.
		settled := books.Fields{}
		for k, v := range merged {
			settled[k] = v
		}
		for _, c := range conflicts {
			settled[c.Field] = base[c.Field]
		}
		b.SyncedContent, b.SyncState = books.Rebase(b.SyncedContent, settled, remote.Content), "conflict"
		return conflicts, nil
	}
	// Push only if the app has something to add, or a tag lags behind its line.
	push := !books.TagsAgree(theirs)
	for _, k := range books.Keys {
		v, ok := theirs[k]
		push = push || !ok || v != merged[k]
	}
	content := remote.Content
	if push {
		content = books.Patch(content, merged)
		if err := s.memosFor(user).UpdateMemo(ctx, token, name, content); err != nil {
			return nil, err
		}
	}
	b.SyncedContent, b.SyncState = content, "synced"
	return nil, nil
}

// syncUser imports and then syncs every book of one connected user. The error
// is from the import.
func (s *Server) syncUser(ctx context.Context, userID int64) (added, skipped int, err error) {
	added, skipped, seen, err := s.pull(ctx, userID)
	list, lerr := s.store.ListBooks(ctx, userID)
	if lerr != nil {
		return added, skipped, lerr
	}
	created := false
	for _, b := range list {
		// The import listing already shows this memo is unchanged. Skipping
		// it keeps requests low: Memos limits how fast they may come.
		if content, ok := seen[b.MemoName]; ok && b.SyncState == "synced" && content == b.SyncedContent {
			continue
		}
		// New memos are spaced out, as after an import there can be many.
		if b.MemoName == "" {
			if created {
				select {
				case <-ctx.Done():
				case <-time.After(2 * time.Second):
				}
			}
			created = true
		}
		if ctx.Err() != nil || !s.syncOne(ctx, userID, b.ID) {
			break
		}
	}
	return added, skipped, err
}

// syncOne reports whether the user is still connected.
func (s *Server) syncOne(ctx context.Context, userID, bookID int64) bool {
	defer s.lock(userID)()
	user, err := s.store.GetUser(ctx, userID)
	if err != nil {
		return false
	}
	token, err := s.getToken(ctx, user)
	if err != nil {
		return false
	}
	if err := s.syncBook(ctx, user, token, bookID); statusOf(err) == http.StatusUnauthorized {
		_ = s.store.ClearUserToken(ctx, userID)
		return false
	}
	return true
}

// pollDue applies the user's background check interval. A live stream makes
// checks less urgent, so then they are at least 30 minutes apart.
func pollDue(minutes int, live bool, since time.Duration) bool {
	if minutes <= 0 {
		return false
	}
	if live {
		minutes = max(minutes, 30)
	}
	return since >= time.Duration(minutes)*time.Minute
}

// RunSync follows live updates, and also polls as a backup, at each user's
// chosen interval.
func (s *Server) RunSync(ctx context.Context) {
	go s.watch(ctx)
	last := map[int64]time.Time{}
	wait := time.Minute // the live stream already syncs on connect
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = 5*time.Minute + rand.N(30*time.Second)
		ids, err := s.store.ConnectedUserIDs(ctx)
		if err != nil {
			s.logger.Error("sync users", "err", err)
		}
		for _, id := range ids {
			u, err := s.store.GetUser(ctx, id)
			if err != nil {
				continue
			}
			_, live := s.live.Load(id)
			if !pollDue(u.SyncMinutes, live, time.Since(last[id])) {
				continue
			}
			last[id] = time.Now()
			_, _, _ = s.syncUser(ctx, id)
			s.syncList(ctx, id)
		}
	}
}

// reason sorts a failure into the causes "Sync now" can explain.
func reason(err error) string {
	var netErr net.Error
	var syntax *json.SyntaxError
	var badType *json.UnmarshalTypeError
	switch {
	case statusOf(err) != 0:
		return strconv.Itoa(statusOf(err))
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout():
		return "slow"
	case errors.As(err, &netErr):
		return "connect"
	case errors.As(err, &syntax) || errors.As(err, &badType):
		return "reply"
	}
	return "app"
}
