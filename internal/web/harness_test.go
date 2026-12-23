package web

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"memos-book-club/internal/auth"
	"memos-book-club/internal/config"
	"memos-book-club/internal/memos"
	"memos-book-club/internal/store"
)

// testEnv wires a full Server against a fake Memos.
type testEnv struct {
	fake   *fakeMemosForWeb
	app    *Server
	srv    *httptest.Server
	store  *store.Store
	memos  *httptest.Server
	client *http.Client
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()

	// Start fake Memos with a demo user.
	fake := newFakeMemosForWeb()
	memosSrv := httptest.NewServer(fake.Handler())

	cfg := &config.Config{
		MemosURL:     memosSrv.URL,
		SecretKey:    strings.Repeat("k", 32),
		DataDir:      t.TempDir(),
		CookieSecure: false, // so cookie is sent over http in tests
	}
	if err := os.Setenv("LISTEN_PORT", "0"); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(cfg.DataDir)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	crypto, err := auth.NewCrypto([]byte(cfg.SecretKey))
	if err != nil {
		t.Fatal(err)
	}
	mc, err := memos.NewClient(cfg.MemosURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	s, err := NewServer(Deps{Cfg: cfg, Store: st, Crypto: crypto, Memos: mc, Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())

	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	env := &testEnv{fake: fake, app: s, srv: srv, store: st, memos: memosSrv, client: client}
	t.Cleanup(func() {
		srv.Close()
		memosSrv.Close()
		st.Close()
	})
	return env
}

func (e *testEnv) url(path string) string { return e.srv.URL + path }

func (e *testEnv) get(t *testing.T, path string) *http.Response {
	t.Helper()
	resp, err := e.client.Get(e.url(path))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func (e *testEnv) postForm(t *testing.T, path string, values url.Values, extra map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, e.url(path), strings.NewReader(values.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	// Default: simulate a same-origin browser so CrossOriginProtection allows.
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// login does a full password login and returns the session cookie.
func (e *testEnv) login(t *testing.T) {
	t.Helper()
	resp := e.postForm(t, "/login", url.Values{
		"username": {"steven"},
		"password": {"secret"},
	}, nil)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("login: status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

var _ = context.Background
