package web

import (
	"io"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"memos-book-club/internal/books"
)

func TestISBN(t *testing.T) {
	for in, want := range map[string]bool{"978-0-441-47812-5": true, "080442957X": true, "9780441478124": false, "abc": false} {
		if _, ok := books.CleanISBN(in); ok != want {
			t.Errorf("%s: got %v", in, ok)
		}
	}
}

func TestBookPagesAndIsolation(t *testing.T) {
	e := newTestEnv(t)
	e.login(t)
	ctx := t.Context()
	users, err := e.store.ListUsersForTest()
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.store.UpsertUser(ctx, e.memos.URL, "users/other")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = e.store.AddBook(ctx, users[0].ID, books.Book{Title: "=Mine", Status: "to-read", ISBN: "9780441478125"})
	theirs, _ := e.store.AddBook(ctx, other.ID, books.Book{Title: "Secret", Status: "to-read"})
	if _, err := e.store.GetBook(ctx, users[0].ID, theirs); err == nil {
		t.Fatal("read another user's book")
	}
	if e.store.DeleteBook(ctx, users[0].ID, theirs) == nil {
		t.Fatal("deleted another user's book")
	}
	for path, want := range map[string]string{
		"/books": "=Mine", "/want?q=9780441478125": "On your want list",
		"/books/export.csv": "'=Mine", "/books/add": "Enter manually",
	} {
		res := e.get(t, path)
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || !strings.Contains(string(body), want) || strings.Contains(string(body), "Secret") {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
	if res := e.postForm(t, "/books", url.Values{"title": {"x"}}, map[string]string{"Sec-Fetch-Site": "cross-site"}); res.StatusCode != 403 {
		t.Errorf("csrf: %d", res.StatusCode)
	}
}

func TestTwoWaySync(t *testing.T) {
	e := newTestEnv(t)
	e.login(t)
	ctx := t.Context()
	users, _ := e.store.ListUsersForTest()
	uid := users[0].ID
	if err := e.store.SetUserSpace(ctx, uid, "spaces/books"); err != nil {
		t.Fatal(err)
	}
	e.postForm(t, "/books", url.Values{"title": {"Piranesi"}}, nil).Body.Close()
	list, _ := e.store.ListBooks(ctx, uid)
	id := list[0].ID
	path := "/books/" + strconv.FormatInt(id, 10)
	open := func() books.Book {
		e.get(t, path).Body.Close()
		b, _ := e.store.GetBook(ctx, uid, id)
		return b
	}

	// Pull an edit made in Memos.
	e.fake.memo = strings.Replace(e.fake.memo, "**Status:** to-read", "**Status:** reading", 1)
	if b := open(); b.Status != "reading" || b.SyncState != "synced" {
		t.Fatalf("pull: %+v", b)
	}

	// Both sides change the status.
	b, _ := e.store.GetBook(ctx, uid, id)
	b.Status = "finished"
	if err := e.store.UpdateBook(ctx, uid, b); err != nil {
		t.Fatal(err)
	}
	e.fake.memo = strings.Replace(e.fake.memo, "**Status:** reading", "**Status:** dropped", 1)
	if b := open(); b.SyncState != "conflict" || !strings.Contains(e.fake.memo, "dropped") {
		t.Fatalf("conflict: %+v", b)
	}
	e.postForm(t, path+"/resolve", url.Values{"status": {"local"}}, nil).Body.Close()
	if b := open(); b.SyncState != "synced" || !strings.Contains(e.fake.memo, "**Status:** finished") {
		t.Fatalf("resolve: %+v\n%s", b, e.fake.memo)
	}

	// Deleted in Memos: keep the book, recreate only when asked.
	e.fake.memo = ""
	if b := open(); b.SyncState != "deleted in Memos" || e.fake.memo != "" {
		t.Fatalf("delete: %+v", b)
	}
	e.postForm(t, path+"/recreate", nil, nil).Body.Close()
	if b := open(); b.SyncState != "synced" || e.fake.memo == "" {
		t.Fatalf("recreate: %+v", b)
	}
}

func TestWantListQuickActionsAndTheme(t *testing.T) {
	e := newTestEnv(t)
	e.login(t)
	ctx := t.Context()
	users, _ := e.store.ListUsersForTest()
	uid := users[0].ID
	if err := e.store.SetUserSpace(ctx, uid, "spaces/books"); err != nil {
		t.Fatal(err)
	}
	e.postForm(t, "/books", url.Values{"title": {"Piranesi"}}, nil).Body.Close()
	e.app.syncList(ctx, uid)
	if !strings.Contains(e.fake.list, "**Piranesi**") {
		t.Fatalf("list: %q", e.fake.list)
	}
	e.fake.list = "" // deleted in Memos
	e.app.syncList(ctx, uid)
	if !strings.Contains(e.fake.list, "1 books") {
		t.Fatalf("recreate: %q", e.fake.list)
	}
	list, _ := e.store.ListBooks(ctx, uid)
	e.postForm(t, "/books/"+strconv.FormatInt(list[0].ID, 10)+"/quick", url.Values{"action": {"reading"}}, nil).Body.Close()
	e.app.syncList(ctx, uid)
	if !strings.Contains(e.fake.list, "0 books") {
		t.Fatalf("after reading: %q", e.fake.list)
	}

	e.postForm(t, "/settings", url.Values{"theme": {"paper"}}, nil).Body.Close()
	res := e.get(t, "/settings")
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(body), `data-theme="paper"`) {
		t.Fatal("theme not applied")
	}
	if u, _ := e.store.GetUser(ctx, uid); u.WantListEnabled {
		t.Fatal("unchecked box should turn the list off")
	}
}
