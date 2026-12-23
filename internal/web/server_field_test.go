package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"memos-book-club/internal/config"
)

// The same username on another server must be a separate account.
func TestSameNameOnAnotherServerIsSeparate(t *testing.T) {
	e := newTestEnv(t)
	other := httptest.NewServer(newFakeMemosForWeb().Handler())
	defer other.Close()

	for _, server := range []string{e.memos.URL, other.URL} {
		resp := e.postForm(t, "/login", url.Values{"server": {server}, "username": {"steven"}, "password": {"secret"}}, nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("login to %s: status %d", server, resp.StatusCode)
		}
	}
	users, err := e.store.ListUsersForTest()
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 2 || users[0].Server == users[1].Server {
		t.Fatalf("want two accounts on two servers, got %d", len(users))
	}
}

func TestServerAllowlist(t *testing.T) {
	e := newTestEnv(t)
	e.app.cfg.AllowedMemosURLs = []string{"https://memos.example.com"}
	resp := e.postForm(t, "/login", url.Values{"server": {"http://evil.example"}, "username": {"a"}, "password": {"b"}}, nil)
	resp.Body.Close()
	if users, _ := e.store.ListUsersForTest(); len(users) != 0 || resp.StatusCode == http.StatusSeeOther {
		t.Fatal("signed in to a server outside the allowlist")
	}
}

func TestNormalizeServerURL(t *testing.T) {
	for in, want := range map[string]string{
		"Memos.Example.com/":             "https://memos.example.com",
		"https://memos.example.com.:443": "https://memos.example.com",
		"http://memos:5230/sub/":         "http://memos:5230/sub",
		"ftp://memos":                    "",
		"http://user:pw@memos":           "",
		"javascript:alert(1)":            "",
	} {
		if got, _ := config.NormalizeServerURL(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
