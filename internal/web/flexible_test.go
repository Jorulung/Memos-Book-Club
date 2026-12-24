package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"memos-book-club/internal/config"
)

func TestSettingsAreSaved(t *testing.T) {
	e := newTestEnv(t)
	e.login(t)
	save := func(v url.Values) {
		resp := e.postForm(t, "/settings", v, nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("save: %d", resp.StatusCode)
		}
	}
	save(url.Values{"visibility": {"PRIVATE"}, "sync_minutes": {"15"}, "google_key": {"abc"}})
	save(url.Values{"visibility": {"bogus"}}) // keeps visibility, interval and key
	users, _ := e.store.ListUsersForTest()
	u := users[0]
	if u.Visibility != "PRIVATE" || u.SyncMinutes != 15 || u.LiveUpdates || len(u.GoogleKeyEncrypted) == 0 {
		t.Fatalf("saved: %+v", u)
	}
	page := e.get(t, "/settings")
	page.Body.Close()
	if page.StatusCode != http.StatusOK {
		t.Fatalf("settings page: %d", page.StatusCode)
	}
	save(url.Values{"remove_google_key": {"on"}})
	if users, _ = e.store.ListUsersForTest(); users[0].GoogleKeyEncrypted != nil {
		t.Fatal("key not removed")
	}
}

func TestHTTPSDetection(t *testing.T) {
	s := &Server{cfg: &config.Config{CookieAuto: true}}
	r := httptest.NewRequest(http.MethodGet, "http://app/", nil)
	if s.secure(r) {
		t.Fatal("plain HTTP marked secure")
	}
	r.Header.Set("X-Forwarded-Proto", "https")
	if !s.secure(r) || s.cookieName(r) != "__Host-btsession" {
		t.Fatal("HTTPS behind a proxy not detected")
	}
}

func TestPollDue(t *testing.T) {
	if pollDue(0, false, time.Hour) || pollDue(5, true, 10*time.Minute) || !pollDue(5, false, 6*time.Minute) {
		t.Fatal("wrong interval")
	}
}
