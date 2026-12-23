package web

import (
	"context"
	"net/http"
	"strings"
	"time"

	"memos-book-club/internal/books"
	"memos-book-club/internal/store"
)

const wantList = "want-to-read"

// queueList updates the combined memo shortly, merging changes within 2 s.
func (s *Server) queueList(userID int64) {
	s.timerMu.Lock()
	defer s.timerMu.Unlock()
	if t := s.timers[userID]; t != nil {
		t.Stop()
	}
	s.timers[userID] = time.AfterFunc(2*time.Second, func() { s.syncList(context.Background(), userID) })
}

// sameList ignores the date line, so a new day alone causes no update.
func sameList(a, b string) bool {
	strip := func(v string) string {
		lines := strings.Split(strings.TrimSpace(v), "\n")
		if len(lines) > 1 {
			_, count, _ := strings.Cut(lines[1], "·")
			lines[1] = count
		}
		return strings.Join(lines, "\n")
	}
	return strip(a) == strip(b)
}

// syncList writes the "Want to Read" memo. The app owns it, so hand edits
// are overwritten and a deleted memo is recreated.
func (s *Server) syncList(ctx context.Context, userID int64) {
	defer s.lock(userID)()
	user, err := s.store.GetUser(ctx, userID)
	if err != nil || !user.WantListEnabled {
		return
	}
	token, err := s.getToken(ctx, user)
	if err != nil {
		return
	}
	if err := s.writeList(ctx, user, token); err != nil {
		s.logger.Warn("list sync failed", "user", userID, "status", statusOf(err))
	}
}

func (s *Server) writeList(ctx context.Context, user *store.User, token string) error {
	all, err := s.store.ListBooks(ctx, user.ID)
	if err != nil {
		return err
	}
	m, err := s.store.GetListMemo(ctx, user.ID, wantList)
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation(user.TZ)
	if err != nil {
		loc = time.UTC
	}
	content := books.WantList(all, time.Now().In(loc).Format(time.DateOnly))

	if m.MemoID != "" {
		name := m.MemoName
		if name == "" {
			name = "memos/" + m.MemoID // the create reply may have been lost
		}
		remote, err := s.memosFor(user).GetMemo(ctx, token, name)
		switch {
		case err == nil:
			if !sameList(remote.Content, content) {
				if err := s.memosFor(user).UpdateMemo(ctx, token, name, content); err != nil {
					return err
				}
			}
			m.MemoName, m.Content, m.State = name, content, "synced"
			return s.store.SaveListMemo(ctx, user.ID, wantList, m)
		case statusOf(err) != http.StatusNotFound:
			return err
		case m.MemoName != "": // deleted in Memos
			m = store.ListMemo{}
		}
	}
	if user.Space == "" || (m.MemoID == "" && len(books.ToRead(all)) == 0) {
		return nil
	}
	if m.MemoID == "" {
		m.MemoID, m.State = newMemoID(), "pending"
		if err := s.store.SaveListMemo(ctx, user.ID, wantList, m); err != nil {
			return err
		}
	}
	created, err := s.memosFor(user).CreateMemo(ctx, token, m.MemoID, content, user.Visibility, user.Space)
	if err != nil {
		return err
	}
	m.MemoName, m.Content, m.State = created.Name, content, "synced"
	return s.store.SaveListMemo(ctx, user.ID, wantList, m)
}
