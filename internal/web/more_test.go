package web

import (
	"io"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"memos-book-club/internal/books"
)

func TestReadToggleFiltersAndDelete(t *testing.T) {
	e := newTestEnv(t)
	e.login(t)
	ctx := t.Context()
	users, _ := e.store.ListUsersForTest()
	uid := users[0].ID
	if err := e.store.SetUserSpace(ctx, uid, "spaces/books"); err != nil {
		t.Fatal(err)
	}
	cover := "https://covers.openlibrary.org/b/id/1-M.jpg"
	e.postForm(t, "/books", url.Values{"title": {"Piranesi"}, "cover_url": {cover}}, nil).Body.Close()
	list, _ := e.store.ListBooks(ctx, uid)
	id := list[0].ID
	path := "/books/" + strconv.FormatInt(id, 10)
	if list[0].CoverURL != cover || !strings.Contains(e.fake.memo, "![cover]("+cover+")") {
		t.Fatalf("cover: %+v", list[0])
	}
	quick := func(a string) books.Book {
		e.postForm(t, path+"/quick", url.Values{"action": {a}}, nil).Body.Close()
		b, _ := e.store.GetBook(ctx, uid, id)
		return b
	}
	if b := quick("read"); b.Status != "finished" || b.FinishedOn == "" {
		t.Fatalf("read: %+v", b)
	}
	if b := quick("unread"); b.Status != "to-read" || b.FinishedOn != "" {
		t.Fatalf("unread: %+v", b)
	}
	for p, want := range map[string]bool{"/books?status=to-read": true, "/books?status=reading": false, "/books?owned=1": false, "/stats": false, "/want?sort=added": true} {
		res := e.get(t, p)
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || strings.Contains(string(body), "Piranesi") != want {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}
	e.postForm(t, path+"/delete", url.Values{"delete_memo": {"on"}}, nil).Body.Close()
	if left, _ := e.store.ListBooks(ctx, uid); len(left) != 0 || e.fake.memo != "" {
		t.Fatal("book or memo not deleted")
	}
}

func TestAddAsksForDetails(t *testing.T) {
	e := newTestEnv(t)
	e.login(t)
	res := e.postForm(t, "/books", url.Values{"title": {"Emma"}}, nil)
	res.Body.Close()
	loc := res.Header.Get("Location")
	if !strings.HasSuffix(loc, "?new=add") {
		t.Fatalf("after add: %q", loc)
	}
	res = e.get(t, loc)
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	_, rest, ok := strings.Cut(string(body), `name="version" value="`)
	if !ok || !strings.Contains(string(body), "Save details") {
		t.Fatal("no details prompt")
	}
	v, _, _ := strings.Cut(rest, `"`)
	path, _, _ := strings.Cut(loc, "?")
	res = e.postForm(t, path, url.Values{"version": {v}, "new": {"add"}, "status": {"reading"}, "rating": {"4"}}, nil)
	res.Body.Close()
	if !strings.HasPrefix(res.Header.Get("Location"), "/books/add?added=") {
		t.Fatalf("after save: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
}
