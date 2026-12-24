package web

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"memos-book-club/internal/books"
	"memos-book-club/internal/stats"
)

func (s *Server) bookRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /books", s.requireAuth(s.handleLibrary))
	mux.HandleFunc("GET /books/add", s.requireAuth(s.handleAddPage))
	mux.HandleFunc("GET /books/export.csv", s.requireAuth(s.handleExport))
	mux.HandleFunc("POST /books", s.requireAuth(s.handleAdd))
	mux.HandleFunc("GET /books/{id}", s.requireAuth(s.handleBook))
	mux.HandleFunc("POST /books/{id}", s.requireAuth(s.handleBookSave))
	mux.HandleFunc("POST /books/{id}/delete", s.requireAuth(s.handleBookDelete))
	mux.HandleFunc("POST /sync", s.requireAuth(s.handleSyncNow))
	mux.HandleFunc("POST /books/{id}/resolve", s.requireAuth(s.handleResolve))
	mux.HandleFunc("POST /books/{id}/recreate", s.requireAuth(s.handleRecreate))
	mux.HandleFunc("GET /settings", s.requireAuth(s.handleSettings))
	mux.HandleFunc("POST /settings", s.requireAuth(s.handleSettingsSave))
	mux.HandleFunc("POST /books/{id}/quick", s.requireAuth(s.handleQuick))
	mux.HandleFunc("GET /scan", s.requireAuth(s.handleScan))
	mux.HandleFunc("GET /scan/lookup", s.requireAuth(s.handleScanLookup))
	mux.HandleFunc("GET /stats", s.requireAuth(s.handleStats))
	mux.HandleFunc("GET /covers/{hash}", s.requireAuth(s.handleCover))
	mux.HandleFunc("GET /import", s.requireAuth(s.handleImportPage))
	mux.HandleFunc("POST /import", s.requireAuth(s.handleImport))
	mux.HandleFunc("GET /signout", s.requireAuth(s.handleSignOutPage))
	mux.HandleFunc("GET /want", s.requireAuth(s.handleWant))
}

type addData struct {
	Query, Error, Warning, Added string
	Results                      []books.Book
	Draft                        books.Book
}

func (s *Server) handleAddPage(w http.ResponseWriter, r *http.Request) {
	d := addData{Query: strings.TrimSpace(r.URL.Query().Get("q"))}
	if d.Query != "" && len(d.Query) <= 200 {
		var err error
		if d.Results, err = s.lookup.Search(s.lookupCtx(r), d.Query); err != nil {
			d.Error = "Lookup is unavailable. Enter the book below."
		} else if len(d.Results) == 0 {
			d.Error = "Nothing found. Enter the book below."
		}
		if isbn, ok := books.CleanISBN(d.Query); ok {
			d.Draft.ISBN = isbn
		}
	}
	d.Added = s.addedTitle(r)
	s.render(w, r, "add", pageData{Title: "Add a book", Data: d})
}

func sameBook(a, b books.Book) bool {
	return (a.ISBN != "" && a.ISBN == b.ISBN) ||
		(strings.EqualFold(a.Title, b.Title) && strings.EqualFold(a.Authors, b.Authors))
}

func (s *Server) handleAdd(w http.ResponseWriter, r *http.Request) {
	user := userFromCtx(r.Context())
	year, _ := strconv.Atoi(r.FormValue("year"))
	b := books.Book{
		Title:    oneLine(r.FormValue("title")),
		Authors:  oneLine(r.FormValue("authors")),
		Year:     max(year, 0),
		Owned:    r.FormValue("owned") != "",
		Status:   "to-read",
		CoverURL: books.CoverURL(r.FormValue("cover_url")),
	}
	fail := func(d addData) {
		d.Draft = b
		s.render(w, r, "add", pageData{Title: "Add a book", Data: d})
	}
	if raw := strings.TrimSpace(r.FormValue("isbn")); raw != "" {
		isbn, ok := books.CleanISBN(raw)
		if !ok {
			b.ISBN = raw
			fail(addData{Error: "That ISBN is not valid."})
			return
		}
		b.ISBN = isbn
	}
	if b.Title == "" || len(b.Title) > 500 || len(b.Authors) > 1024 {
		fail(addData{Error: "Enter a title (and keep fields short)."})
		return
	}
	all, err := s.store.ListBooks(r.Context(), user.ID)
	if err != nil {
		s.renderError(w, r, 500, "Could not read your library.")
		return
	}
	if r.FormValue("anyway") == "" && slices.ContainsFunc(all, func(o books.Book) bool { return sameBook(o, b) }) {
		fail(addData{Warning: "This book is already in your library."})
		return
	}
	b.MemoID = newMemoID()
	if b.ID, err = s.store.AddBook(r.Context(), user.ID, b); err != nil {
		s.renderError(w, r, 500, "Could not save the book.")
		return
	}
	if r.FormValue("shelf") != "" { // shelf mode stays on the scan page
		s.syncOne(r.Context(), user.ID, b.ID)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.syncOne(r.Context(), user.ID, b.ID)
	from := "add"
	if r.FormValue("back") == "/want" {
		from = "want"
	}
	http.Redirect(w, r, "/books/"+strconv.FormatInt(b.ID, 10)+"?new="+from, http.StatusSeeOther)
}

// afterAdd is where the details step leads, or "" outside that step.
func afterAdd(from string, id int64) string {
	page := map[string]string{"add": "/books/add", "want": "/want"}[from]
	if page == "" {
		return ""
	}
	return page + "?added=" + strconv.FormatInt(id, 10)
}

// addedTitle names the book just added, for a confirmation line.
func (s *Server) addedTitle(r *http.Request) string {
	id, _ := strconv.ParseInt(r.URL.Query().Get("added"), 10, 64)
	b, err := s.store.GetBook(r.Context(), userFromCtx(r.Context()).ID, id)
	if err != nil {
		return ""
	}
	return b.Title
}

func oneLine(v string) string { return strings.Join(strings.Fields(v), " ") }

// saveAndSync pushes an already saved book, then shows it.
func (s *Server) saveAndSync(w http.ResponseWriter, r *http.Request, id int64) {
	s.syncOne(r.Context(), userFromCtx(r.Context()).ID, id)
	http.Redirect(w, r, "/books/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// version detects a form filled in before the book last changed.
func version(b books.Book) string {
	sum := sha256.Sum256([]byte(books.Memo(b)))
	return hex.EncodeToString(sum[:8])
}

// handleSyncNow imports and syncs while the user waits, then reports.
func (s *Server) handleSyncNow(w http.ResponseWriter, r *http.Request) {
	user := userFromCtx(r.Context())
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	added, skipped, err := s.syncUser(ctx, user.ID)
	// Not ctx: a slow sync must not be reported as a failed one.
	all, lerr := s.store.ListBooks(r.Context(), user.ID)
	waiting := 0
	for _, b := range all {
		if b.SyncState != "synced" {
			waiting++
		}
	}
	// Redirect, so reloading the page does not sync again.
	v := url.Values{"synced": {"ok"}, "imported": {strconv.Itoa(added)}, "skipped": {strconv.Itoa(skipped)}, "waiting": {strconv.Itoa(waiting)}}
	switch {
	case user.Space == "":
		v.Set("synced", "nospace")
	case err != nil || lerr != nil:
		v.Set("synced", "failed")
		v.Set("why", reason(cmp.Or(err, lerr)))
	}
	http.Redirect(w, r, "/books?"+v.Encode(), http.StatusSeeOther)
}

// syncMessage words the result of "Sync now" from numbers in the address.
func syncMessage(q url.Values) string {
	n := func(k string) int { v, _ := strconv.Atoi(q.Get(k)); return v }
	switch q.Get("synced") {
	case "ok":
		return fmt.Sprintf("Sync finished. %d imported, %d skipped, %d need attention.", n("imported"), n("skipped"), n("waiting"))
	case "nospace":
		return "Choose a space first, under Spaces."
	case "failed":
		why := map[string]string{
			"401":     "Memos rejected the app's token. Disconnect Memos and sign in again.",
			"slow":    "It took too long. Wait a minute and try again.",
			"connect": "The app could not connect to Memos.",
			"reply":   "Memos sent a reply the app could not read.",
		}[q.Get("why")]
		if why == "" && n("why") != 0 {
			why = fmt.Sprintf("Memos answered with error %d.", n("why"))
		}
		if why == "" {
			why = "The app hit an internal error. The logs have the details."
		}
		return "Could not import new memos. " + why + fmt.Sprintf(" %d books still need syncing.", n("waiting"))
	}
	return ""
}

func (s *Server) handleSignOutPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "signout", pageData{Title: "Sign out", Data: map[string]any{"AppToken": userFromCtx(r.Context()).AppCreatedToken}})
}

func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request) {
	uid := userFromCtx(r.Context()).ID
	unlock := s.lock(uid)
	b, ok := s.book(w, r)
	if !ok {
		unlock()
		return
	}
	conflicts, err := s.store.ListConflicts(r.Context(), uid, b.ID)
	base, perr := books.Parse(b.SyncedContent, nil)
	if err != nil || perr != nil {
		unlock()
		s.renderError(w, r, 500, "Could not read the conflict.")
		return
	}
	mine := b.Fields()
	for _, c := range conflicts {
		// The Memos value is now seen. It must match what the user was shown.
		// Browsers submit newlines as CRLF; memos are compared with LF.
		switch strings.ReplaceAll(r.FormValue(c.Field), "\r\n", "\n") {
		case "remote:" + c.Remote:
			mine[c.Field], base[c.Field] = c.Remote, c.Remote
		case "local":
			base[c.Field] = c.Remote
		}
	}
	if err := mine.Validate(); err != nil {
		unlock()
		s.renderError(w, r, 400, "Those choices do not fit together: "+err.Error())
		return
	}
	b.Apply(mine)
	b.SyncedContent = books.Rebase(b.SyncedContent, base, b.SyncedContent)
	err = s.store.UpdateBook(r.Context(), uid, b)
	unlock()
	if err != nil {
		s.renderError(w, r, 500, "Could not save your choice.")
		return
	}
	s.saveAndSync(w, r, b.ID)
}

func (s *Server) handleRecreate(w http.ResponseWriter, r *http.Request) {
	uid := userFromCtx(r.Context()).ID
	unlock := s.lock(uid)
	b, ok := s.book(w, r)
	if ok && b.SyncState == "deleted in Memos" {
		b.MemoID, b.MemoName, b.SyncedContent, b.SyncState = newMemoID(), "", "", "pending"
		if err := s.store.UpdateBook(r.Context(), uid, b); err != nil {
			s.logger.Error("recreate", "user", uid, "err", err)
		}
	}
	unlock()
	if ok {
		s.saveAndSync(w, r, b.ID)
	}
}

// book loads the signed-in user's book or answers 404.
func (s *Server) book(w http.ResponseWriter, r *http.Request) (books.Book, bool) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	b, err := s.store.GetBook(r.Context(), userFromCtx(r.Context()).ID, id)
	if err != nil {
		s.renderError(w, r, 404, "Book not found.")
		return b, false
	}
	return b, true
}

func (s *Server) handleBook(w http.ResponseWriter, r *http.Request) {
	b, ok := s.book(w, r)
	if !ok {
		return
	}
	uid := userFromCtx(r.Context()).ID
	s.syncOne(r.Context(), uid, b.ID) // pull when a book is opened
	if b, ok = s.book(w, r); !ok {
		return
	}
	conflicts, err := s.store.ListConflicts(r.Context(), uid, b.ID)
	if err != nil {
		s.renderError(w, r, 500, "Could not read the book.")
		return
	}
	// Back returns to the list the person came from, filters included.
	back := "/books"
	if u, err := url.Parse(r.Referer()); err == nil && u.Host == r.Host && (u.Path == "/books" || u.Path == "/want") {
		back = u.RequestURI()
	}
	s.render(w, r, "book", pageData{Title: b.Title, Data: map[string]any{
		"Back": back, "Synopsis": s.synopsis(r.Context(), b),
		"Book": b, "Statuses": books.Statuses, "Ratings": []int{1, 2, 3, 4, 5}, "Conflicts": conflicts, "Version": version(b),
		"New": r.URL.Query().Get("new"), "Skip": afterAdd(r.URL.Query().Get("new"), b.ID)}})
}

func (s *Server) handleBookSave(w http.ResponseWriter, r *http.Request) {
	uid := userFromCtx(r.Context()).ID
	unlock := sync.OnceFunc(s.lock(uid))
	defer unlock()
	b, ok := s.book(w, r)
	if !ok {
		return
	}
	if r.FormValue("version") != version(b) {
		s.renderError(w, r, 409, "This book changed since you opened it. Go back and reload.")
		return
	}
	status := r.FormValue("status")
	rating, err := strconv.Atoi(cmp.Or(r.FormValue("rating"), "0"))
	start, finish := r.FormValue("started_on"), r.FormValue("finished_on")
	notes := strings.ReplaceAll(r.FormValue("notes"), "\r\n", "\n")
	validDate := func(d string) bool { _, e := time.Parse(time.DateOnly, d); return d == "" || e == nil }
	if status != b.Status {
		loc, e := time.LoadLocation(userFromCtx(r.Context()).TZ)
		if e != nil {
			loc = time.UTC
		}
		today := time.Now().In(loc).Format(time.DateOnly)
		if status == "reading" {
			start = cmp.Or(start, today)
		}
		if status == "finished" {
			finish = cmp.Or(finish, today)
		}
		b.PreviousStatus = b.Status
	}
	if !slices.Contains(books.Statuses, status) || err != nil || rating < 0 || rating > 5 ||
		!validDate(start) || !validDate(finish) || (start != "" && finish != "" && finish < start) || len(notes) > 100<<10 {
		s.renderError(w, r, 400, "Check the values: finish date cannot be before start date.")
		return
	}
	b.Status, b.Rating, b.StartedOn, b.FinishedOn, b.Notes = status, rating, start, finish, notes
	b.Owned = r.FormValue("owned") != ""
	b.SyncState = "pending"
	if err := s.store.UpdateBook(r.Context(), uid, b); err != nil {
		s.renderError(w, r, 500, "Could not save the book.")
		return
	}
	unlock()
	if next := afterAdd(r.FormValue("new"), b.ID); next != "" {
		s.syncOne(r.Context(), uid, b.ID)
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	s.saveAndSync(w, r, b.ID)
}

func (s *Server) handleBookDelete(w http.ResponseWriter, r *http.Request) {
	uid := userFromCtx(r.Context()).ID
	defer s.lock(uid)()
	b, ok := s.book(w, r)
	if !ok {
		return
	}
	if r.FormValue("delete_memo") != "" && b.MemoName != "" {
		token, user, ok := s.userToken(w, r)
		if !ok {
			return
		}
		if err := s.memosFor(user).DeleteMemo(r.Context(), token, b.MemoName); err != nil && statusOf(err) != http.StatusNotFound {
			s.renderError(w, r, 502, "Memos did not delete the memo, so the book was kept. Try again.")
			return
		}
	}
	if r.FormValue("delete_memo") == "" && b.MemoName != "" {
		if err := s.store.IgnoreMemo(r.Context(), uid, b.MemoName); err != nil {
			s.renderError(w, r, 500, "Could not remove the book.")
			return
		}
	}
	if err := s.store.DeleteBook(r.Context(), uid, b.ID); err != nil {
		s.renderError(w, r, 500, "Could not remove the book.")
		return
	}
	s.queueList(userFromCtx(r.Context()).ID)
	// Return to the list the book was removed from, keeping its filters.
	back := "/books"
	if v := r.FormValue("back"); v != "" {
		back = backTo(v)
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// handleQuick serves the one-tap buttons on the want list.
func (s *Server) handleQuick(w http.ResponseWriter, r *http.Request) {
	uid := userFromCtx(r.Context()).ID
	unlock := sync.OnceFunc(s.lock(uid))
	defer unlock()
	b, ok := s.book(w, r)
	if !ok {
		return
	}
	loc, err := time.LoadLocation(userFromCtx(r.Context()).TZ)
	if err != nil {
		loc = time.UTC
	}
	today := time.Now().In(loc).Format(time.DateOnly)
	setStatus := func(v string) {
		if v != b.Status {
			b.PreviousStatus, b.Status = b.Status, v
		}
	}
	switch r.FormValue("action") {
	case "owned":
		b.Owned = true
	case "unowned":
		b.Owned = false
	case "reading":
		if b.Status == "to-read" {
			setStatus("reading")
			b.StartedOn = cmp.Or(b.StartedOn, today)
		}
	case "read":
		setStatus("finished")
		b.FinishedOn = cmp.Or(b.FinishedOn, today)
		if b.StartedOn > b.FinishedOn {
			b.StartedOn = b.FinishedOn
		}
	case "unread":
		if b.Status == "finished" {
			prev := b.PreviousStatus
			if prev == "" || prev == "finished" {
				prev = "to-read"
			}
			setStatus(prev)
			b.FinishedOn = ""
		}
	default:
		s.renderError(w, r, 400, "Unknown action.")
		return
	}
	b.SyncState = "pending"
	if err := s.store.UpdateBook(r.Context(), uid, b); err != nil {
		s.renderError(w, r, 500, "Could not save the book.")
		return
	}
	unlock()
	s.syncOne(r.Context(), uid, b.ID)
	s.queueList(uid)
	http.Redirect(w, r, backTo(r.FormValue("back")), http.StatusSeeOther)
}

var backRe = regexp.MustCompile(`^/(want|books(/\d+)?)$`)

// backTo only allows returning to the library or want list.
func backTo(v string) string {
	u, err := url.Parse(v)
	if err != nil || u.Host != "" || u.Scheme != "" || !backRe.MatchString(u.Path) {
		return "/want"
	}
	return u.String()
}

func matches(b books.Book, q string) bool {
	return q == "" || strings.Contains(strings.ToLower(b.Title+" "+b.Authors+" "+b.ISBN), strings.ToLower(q))
}

func (s *Server) handleLibrary(w http.ResponseWriter, r *http.Request) {
	s.renderLibrary(w, r, syncMessage(r.URL.Query()))
}

func sortBooks(list []books.Book, by string) {
	text := func(a, b string) int { return cmp.Compare(strings.ToLower(a), strings.ToLower(b)) }
	less := map[string]func(a, b books.Book) int{
		"added":  func(a, b books.Book) int { return cmp.Compare(b.ID, a.ID) },
		"title":  func(a, b books.Book) int { return text(a.Title, b.Title) },
		"author": func(a, b books.Book) int { return text(a.Authors, b.Authors) },
		"rating": func(a, b books.Book) int { return cmp.Compare(b.Rating, a.Rating) },
	}[by]
	if less != nil {
		slices.SortStableFunc(list, less)
	}
}

func (s *Server) renderLibrary(w http.ResponseWriter, r *http.Request, message string) {
	uid := userFromCtx(r.Context()).ID
	// Opening the library fetches new memos, at most once a minute.
	if last, ok := s.pulled.Load(uid); !ok || time.Since(last.(time.Time)) > time.Minute {
		s.pulled.Store(uid, time.Now())
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		_, _, _, _ = s.pull(ctx, uid) // failures are logged; "Sync now" explains them
	}
	all, err := s.store.ListBooks(r.Context(), userFromCtx(r.Context()).ID)
	if err != nil {
		s.renderError(w, r, 500, "Could not read your library.")
		return
	}
	q, tab := r.URL.Query().Get("q"), r.URL.Query().Get("tab")
	status, owned := r.URL.Query().Get("status"), r.URL.Query().Get("owned") != ""
	all = slices.DeleteFunc(all, func(b books.Book) bool {
		return !matches(b, q) || (status != "" && b.Status != status) || (owned && !b.Owned) || (tab == "owned" && !b.Owned) || (tab == "read" && b.Status != "finished") ||
			(tab == "reading" && b.Status != "reading") || (tab == "to-read" && b.Status != "to-read")
	})
	sort := r.URL.Query().Get("sort")
	sortBooks(all, sort)
	// The chosen view is remembered in a cookie.
	view := r.URL.Query().Get("view")
	if view == "grid" || view == "list" {
		http.SetCookie(w, &http.Cookie{Name: "view", Value: view, Path: "/", MaxAge: 31536000, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	} else if c, err := r.Cookie("view"); err == nil && c.Value == "list" {
		view = "list"
	} else {
		view = "grid"
	}
	s.render(w, r, "library", pageData{Title: "Library", Data: map[string]any{"Books": all, "Q": q, "Tab": tab, "Status": status, "Owned": owned, "Sort": sort, "View": view,
		"Sorts": [][]string{{"", "Default order"}, {"added", "Recently added"}, {"title", "Title"}, {"author", "Author"}, {"rating", "Highest rated"}}, "Back": backTo(r.URL.RequestURI()),
		"Tabs": [][]string{{"", "All"}, {"reading", "Reading"}, {"to-read", "To read"}, {"read", "Read"}, {"owned", "Owned"}}, "Message": message}})
}

func (s *Server) handleWant(w http.ResponseWriter, r *http.Request) {
	all, err := s.store.ListBooks(r.Context(), userFromCtx(r.Context()).ID)
	if err != nil {
		s.renderError(w, r, 500, "Could not read your list.")
		return
	}
	q, search := r.URL.Query().Get("find"), strings.TrimSpace(r.URL.Query().Get("q"))
	data := map[string]any{"Q": q, "Search": search, "Added": s.addedTitle(r), "Back": "/want"}
	if search != "" && len(search) <= 200 {
		data["Back"] = backTo(r.URL.RequestURI())
		found, err := s.lookup.Search(s.lookupCtx(r), search)
		if isbn, ok := books.CleanISBN(search); ok {
			// A book you have is shown even if the lookup fails.
			if i := slices.IndexFunc(all, func(b books.Book) bool { return b.ISBN == isbn }); i >= 0 {
				found, err = []books.Book{all[i]}, nil
			}
		}
		type result struct {
			Book books.Book
			Have *books.Book
		}
		var results []result
		for _, f := range found {
			res := result{Book: f}
			if i := slices.IndexFunc(all, func(b books.Book) bool { return sameBook(b, f) }); i >= 0 {
				res.Have = &all[i]
			}
			results = append(results, res)
		}
		data["Results"] = results
		if err != nil {
			data["Error"] = "Lookup is unavailable."
		} else if len(results) == 0 {
			data["Error"] = "Nothing found."
		}
	}
	sorts := []string{"author", "title", "added"}
	order, hide := r.URL.Query().Get("sort"), r.URL.Query().Get("hide") != ""
	switch order {
	case "added": // ListBooks is already newest first
	case "title":
		slices.SortFunc(all, func(a, b books.Book) int { return cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)) })
	default:
		order, all = "author", books.ToRead(all)
	}
	all = slices.DeleteFunc(all, func(b books.Book) bool { return b.Status != "to-read" || (hide && b.Owned) || !matches(b, q) })
	data["Sorts"], data["Sort"], data["Hide"] = sorts, order, hide
	data["Books"] = all
	s.render(w, r, "want", pageData{Title: "Want to Read", Data: data})
}

// csvSafe stops spreadsheets from treating a cell as a formula.
func csvSafe(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	all, err := s.store.ListBooks(r.Context(), userFromCtx(r.Context()).ID)
	if err != nil {
		s.renderError(w, r, 500, "Could not export.")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="books.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	c := csv.NewWriter(w)
	c.Write([]string{"title", "authors", "year", "isbn", "owned", "status", "rating", "started", "finished", "notes"})
	for _, b := range all {
		c.Write([]string{csvSafe(b.Title), csvSafe(b.Authors), strconv.Itoa(b.Year), b.ISBN, strconv.FormatBool(b.Owned),
			b.Status, strconv.Itoa(b.Rating), b.StartedOn, b.FinishedOn, csvSafe(b.Notes)})
	}
	c.Flush()
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	all, err := s.store.ListBooks(r.Context(), userFromCtx(r.Context()).ID)
	if err != nil {
		s.renderError(w, r, 500, "Could not read your library.")
		return
	}
	s.render(w, r, "stats", pageData{Title: "Stats", Data: stats.Compute(all)})
}
