package web

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"memos-book-club/internal/books"
	"memos-book-club/internal/store"
)

var coverLineRe = regexp.MustCompile(`!\[cover\]\(([^)\s]+)\)`)

// importMemos adds book memos that exist in Memos but not in the library. It
// also returns the content of every memo seen, by name.
func (s *Server) importMemos(ctx context.Context, user *store.User, token string) (added, skipped int, seen map[string]string, err error) {
	seen = map[string]string{}
	if user.Space == "" {
		return 0, 0, seen, nil
	}
	found, err := s.memosFor(user).ListBookMemos(ctx, token, user.Space, user.MemosUser)
	if err != nil {
		return 0, 0, seen, err
	}
	all, err := s.store.ListBooks(ctx, user.ID)
	if err != nil {
		return 0, 0, seen, err
	}
	ignored, err := s.store.IgnoredMemos(ctx, user.ID)
	if err != nil {
		return 0, 0, seen, err
	}
	for _, m := range found {
		id := strings.TrimPrefix(m.Name, "memos/")
		seen[m.Name] = m.Content
		if ignored[m.Name] || slices.ContainsFunc(all, func(b books.Book) bool { return b.MemoName == m.Name || b.MemoID == id }) {
			continue
		}
		f, err := books.Parse(m.Content, nil)
		if err != nil {
			skipped++
			continue
		}
		if f["status"] == "" {
			f["status"] = "to-read"
		}
		b := books.Book{Status: "to-read", MemoID: id, MemoName: m.Name, SyncedContent: m.Content, SyncState: "synced"}
		b.Apply(f)
		b.PreviousStatus = ""
		if c := coverLineRe.FindStringSubmatch(m.Content); c != nil {
			b.CoverURL = books.CoverURL(c[1])
		}
		if slices.ContainsFunc(all, func(o books.Book) bool { return sameBook(o, b) }) {
			skipped++
			continue
		}
		if b.ID, err = s.store.AddBook(ctx, user.ID, b); err != nil {
			s.logger.Warn("memo not imported", "user", user.ID, "memo", m.Name, "err", err)
			skipped++
			continue
		}
		if err := s.store.UpdateBook(ctx, user.ID, b); err != nil {
			return added, skipped, seen, err
		}
		all = append(all, b)
		added++
	}
	return added, skipped, seen, nil
}

// pull runs an import for one user under their lock.
func (s *Server) pull(ctx context.Context, userID int64) (added, skipped int, seen map[string]string, err error) {
	defer s.lock(userID)()
	user, err := s.store.GetUser(ctx, userID)
	if err != nil {
		return 0, 0, nil, err
	}
	token, err := s.getToken(ctx, user)
	if err != nil {
		return 0, 0, nil, err
	}
	added, skipped, seen, err = s.importMemos(ctx, user, token)
	if err != nil {
		s.logger.Warn("memo import failed", "user", userID, "status", statusOf(err), "err", err)
	}
	if added > 0 {
		s.queueList(userID)
	}
	return added, skipped, seen, err
}
