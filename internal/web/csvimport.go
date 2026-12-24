package web

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"memos-book-club/internal/books"
)

const (
	maxImport     = 10 << 20
	maxImportRows = 50000
)

func (s *Server) handleImportPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "import", pageData{Title: "Import books", Data: map[string]any{}})
}

// parseCSV reads a Goodreads export or this app's own export. Rows that cannot
// be used are counted in bad.
func parseCSV(f io.Reader) (out []books.Book, bad int, err error) {
	c := csv.NewReader(f)
	c.FieldsPerRecord = -1
	rows, err := c.ReadAll()
	if err != nil || len(rows) == 0 {
		return nil, 0, errors.New("That file is not a readable CSV.")
	}
	if len(rows)-1 > maxImportRows {
		return nil, 0, errors.New("That file has more than 50,000 rows.")
	}
	cols := map[string]int{}
	for i, name := range rows[0] {
		cols[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(name, "\ufeff")))] = i
	}
	if _, ok := cols["title"]; !ok {
		return nil, 0, errors.New("That file has no Title column.")
	}
	for _, row := range rows[1:] {
		get := func(names ...string) string {
			for _, n := range names {
				if i, ok := cols[n]; ok && i < len(row) {
					// Undo csvSafe, and Goodreads' ="..." around ISBNs.
					v := strings.TrimSpace(row[i])
					if len(v) > 1 && v[0] == '\'' && strings.ContainsRune("=+-@", rune(v[1])) {
						v = v[1:]
					} else if strings.HasPrefix(v, `="`) {
						v = strings.Trim(v[1:], `"`)
					}
					if v != "" {
						return v
					}
				}
			}
			return ""
		}
		num := func(names ...string) int { n, _ := strconv.Atoi(get(names...)); return max(n, 0) }
		date := func(names ...string) string {
			d := strings.ReplaceAll(get(names...), "/", "-")
			if _, err := time.Parse(time.DateOnly, d); err != nil {
				return ""
			}
			return d
		}
		b := books.Book{
			Title:      oneLine(get("title")),
			Authors:    oneLine(get("authors", "author")),
			Year:       num("year", "original publication year", "year published"),
			Rating:     min(num("rating", "my rating"), 5),
			Owned:      get("owned") == "true" || num("owned copies") > 0,
			StartedOn:  date("started"),
			FinishedOn: date("finished", "date read"),
			Notes:      strings.ReplaceAll(get("notes", "my review"), "\r\n", "\n"),
			Status:     "to-read",
		}
		if isbn, ok := books.CleanISBN(get("isbn13")); ok {
			b.ISBN = isbn
		} else if isbn, ok := books.CleanISBN(get("isbn")); ok {
			b.ISBN = isbn
		}
		switch v := get("status", "exclusive shelf"); {
		case v == "currently-reading":
			b.Status = "reading"
		case v == "read":
			b.Status = "finished"
		case slices.Contains(books.Statuses, v):
			b.Status = v
		}
		if b.Title == "" || len(b.Title) > 500 || len(b.Authors) > 1024 || len(b.Notes) > 100<<10 || b.Fields().Validate() != nil {
			bad++
			continue
		}
		out = append(out, b)
	}
	return out, bad, nil
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	uid := userFromCtx(r.Context()).ID
	show := func(key, msg string) {
		s.render(w, r, "import", pageData{Title: "Import books", Data: map[string]any{key: msg}})
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		show("Error", "Choose a CSV file under 10 MB.")
		return
	}
	defer file.Close()
	found, bad, err := parseCSV(file)
	if err != nil {
		show("Error", err.Error())
		return
	}
	unlock := s.lock(uid)
	all, err := s.store.ListBooks(r.Context(), uid)
	var ids []int64
	skipped := 0
	for _, b := range found {
		if err != nil {
			break
		}
		if slices.ContainsFunc(all, func(o books.Book) bool { return sameBook(o, b) }) {
			skipped++
			continue
		}
		b.MemoID, b.SyncState = newMemoID(), "pending"
		if b.ID, err = s.store.AddBook(r.Context(), uid, b); err == nil {
			err = s.store.UpdateBook(r.Context(), uid, b)
			all, ids = append(all, b), append(ids, b.ID)
		}
	}
	unlock()
	go s.finishImport(r.Context(), uid, ids)
	if err != nil {
		show("Error", fmt.Sprintf("Import stopped after %d books. Try the same file again.", len(ids)))
		return
	}
	show("Result", fmt.Sprintf("%d imported, %d already in your library, %d could not be read.", len(ids), skipped, bad))
}

// finishImport finds covers and creates memos slowly, to respect rate limits.
// Anything left over stays "pending" for the next sync.
func (s *Server) finishImport(ctx context.Context, uid int64, ids []int64) {
	ctx = context.WithoutCancel(ctx) // the request ends before this does
	for _, id := range ids {
		if b, err := s.store.GetBook(ctx, uid, id); err == nil && b.CoverURL == "" && b.ISBN != "" {
			if found, err := s.lookup.Search(ctx, b.ISBN); err == nil && len(found) > 0 && found[0].CoverURL != "" {
				unlock := s.lock(uid)
				if b, err = s.store.GetBook(ctx, uid, id); err == nil {
					b.CoverURL = found[0].CoverURL
					_ = s.store.SetCover(ctx, uid, id, b.CoverURL)
				}
				unlock()
			}
		}
		if !s.syncOne(ctx, uid, id) {
			return
		}
		time.Sleep(2 * time.Second)
	}
}
