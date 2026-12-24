package web

import (
	"encoding/json"
	"net/http"
	"slices"

	"memos-book-club/internal/books"
)

func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("mode")
	if mode != "add" && mode != "shelf" {
		mode = "check"
	}
	s.render(w, r, "scan", pageData{Title: "Scan", Data: mode})
}

// handleScanLookup returns the match for one ISBN, for the user to confirm.
func (s *Server) handleScanLookup(w http.ResponseWriter, r *http.Request) {
	isbn, ok := books.CleanISBN(r.URL.Query().Get("isbn"))
	if !ok {
		http.Error(w, "not a valid ISBN", http.StatusNotFound)
		return
	}
	res, err := s.lookup.Search(s.lookupCtx(r), isbn)
	if err != nil {
		http.Error(w, "lookup failed", http.StatusBadGateway)
		return
	}
	if len(res) == 0 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	b := res[0]
	all, err := s.store.ListBooks(r.Context(), userFromCtx(r.Context()).ID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"isbn": b.ISBN, "title": b.Title, "authors": b.Authors, "year": b.Year, "cover_url": b.CoverURL,
		"duplicate": slices.ContainsFunc(all, func(o books.Book) bool { return sameBook(o, b) }),
	})
}
