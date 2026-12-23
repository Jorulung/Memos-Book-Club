package web

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestRemoveFromLibrary(t *testing.T) {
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
	b := list[0]
	res := e.postForm(t, "/books/"+strconv.FormatInt(b.ID, 10)+"/delete", url.Values{"back": {"/books?tab=owned"}}, nil)
	res.Body.Close()
	if got := res.Header.Get("Location"); got != "/books?tab=owned" {
		t.Errorf("redirect: %q", got)
	}
	ignored, _ := e.store.IgnoredMemos(ctx, uid)
	if left, _ := e.store.ListBooks(ctx, uid); len(left) != 0 || e.fake.memo == "" || !ignored[b.MemoName] {
		t.Fatal("want the book gone, the memo kept and not imported again")
	}
}

// A browser submits newlines in form values as CRLF.
func TestResolveMultilineNotes(t *testing.T) {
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
	b := list[0]
	b.Notes = "from the app"
	if err := e.store.UpdateBook(ctx, uid, b); err != nil {
		t.Fatal(err)
	}
	e.fake.memo = strings.Replace(e.fake.memo, "\n#book", "\n### Notes\nline one\nline two\n\n#book", 1)
	e.get(t, path).Body.Close()
	if b, _ = e.store.GetBook(ctx, uid, id); b.SyncState != "conflict" {
		t.Fatalf("no conflict: %+v", b)
	}
	e.postForm(t, path+"/resolve", url.Values{"notes": {"remote:line one\r\nline two"}}, nil).Body.Close()
	if b, _ = e.store.GetBook(ctx, uid, id); b.SyncState != "synced" || b.Notes != "line one\nline two" {
		t.Fatalf("not resolved: state %q notes %q", b.SyncState, b.Notes)
	}
}
