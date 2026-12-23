package web

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"memos-book-club/internal/books"
)

func coverHash(url string) string {
	if url == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(url))
	return hex.EncodeToString(sum[:])
}

// handleCover serves a cached cover of one of the user's books, fetching it
// the first time.
func (s *Server) handleCover(w http.ResponseWriter, r *http.Request) {
	all, err := s.store.ListBooks(r.Context(), userFromCtx(r.Context()).ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	i := slices.IndexFunc(all, func(b books.Book) bool { return b.CoverURL != "" && coverHash(b.CoverURL) == r.PathValue("hash") })
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	dir := filepath.Join(s.cfg.DataDir, "covers")
	path := filepath.Join(dir, coverHash(all[i].CoverURL)+".jpg")
	img, err := os.ReadFile(path)
	if err != nil {
		if img, err = s.lookup.Cover(r.Context(), all[i].CoverURL); err != nil {
			http.NotFound(w, r)
			return
		}
		// A failed write only means fetching again next time.
		if err := os.MkdirAll(dir, 0o700); err == nil {
			_ = os.WriteFile(path, img, 0o600)
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(img)
}
