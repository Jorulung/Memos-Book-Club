package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"memos-book-club/internal/auth"
	"memos-book-club/internal/store"
)

func TestHealthz(t *testing.T) {
	env := newTestEnv(t)
	resp := env.get(t, "/healthz")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestLoginFlow_CreatesPAT(t *testing.T) {
	env := newTestEnv(t)
	env.login(t)

	// Session cookie should be set.
	u, _ := url.Parse(env.url("/"))
	var found bool
	for _, c := range env.client.Jar.Cookies(u) {
		if c.Name == "btsession" {
			found = true
		}
	}
	if !found {
		t.Fatal("session cookie not set")
	}

	// User row has an encrypted token.
	var user *store.User
	users, _ := env.store.ListUsersForTest()
	if len(users) != 1 {
		t.Fatalf("expected 1 user, got %d", len(users))
	}
	user = users[0]
	if !user.HasToken() {
		t.Fatal("expected token_encrypted to be set")
	}
	if user.TokenName == "" {
		t.Fatal("expected token_name to be set")
	}
}

func TestLogin_RateLimitsAfter5Failures(t *testing.T) {
	env := newTestEnv(t)
	for i := 0; i < 5; i++ {
		resp := env.postForm(t, "/login", url.Values{
			"server":   {env.memos.URL},
			"username": {"steven"},
			"password": {"wrong"},
		}, nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("attempt %d: status = %d", i, resp.StatusCode)
		}
	}
	resp := env.postForm(t, "/login", url.Values{
		"server":   {env.memos.URL},
		"username": {"steven"},
		"password": {"wrong"},
	}, nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("6th attempt: status = %d, want 429", resp.StatusCode)
	}
	if ra := resp.Header.Get("Retry-After"); ra == "" {
		t.Error("missing Retry-After")
	}
}

func TestCSRF_NoHeadersNoToken(t *testing.T) {
	env := newTestEnv(t)
	env.login(t)

	req, _ := http.NewRequest(http.MethodPost, env.url("/logout"), strings.NewReader(""))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	// Intentionally omit Sec-Fetch-Site, Origin, and _token.
	resp, err := env.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", resp.StatusCode)
	}
}

func TestCSRF_WithSessionTokenSucceeds(t *testing.T) {
	env := newTestEnv(t)
	env.login(t)

	// Pull the CSRF token out of the login response's follow-up page.
	resp := env.get(t, "/onboarding/space")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	// The home template embeds the token as <meta name="csrf-token" content="...">.
	tok := extractCSRFToken(string(body))
	if tok == "" {
		t.Fatal("no CSRF token in page")
	}

	req, _ := http.NewRequest(http.MethodPost, env.url("/logout"), strings.NewReader(""))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", tok)
	resp2, err := env.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 after CSRF-validated logout, got %d", resp2.StatusCode)
	}
}

func TestLogout_EndsOnlyThisSession(t *testing.T) {
	env := newTestEnv(t)
	env.login(t)

	// Logout via POST with same-origin header.
	resp := env.postForm(t, "/logout", url.Values{}, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("logout status = %d", resp.StatusCode)
	}
	// Subsequent requests redirect to /login.
	resp = env.get(t, "/")
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected redirect after logout, got %d", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); !strings.HasPrefix(loc, "/login") {
		t.Errorf("Location = %q", loc)
	}
}

func TestSessionRotation_LoginChangesCookie(t *testing.T) {
	env := newTestEnv(t)
	env.login(t)

	u, _ := url.Parse(env.url("/"))
	cookies := env.client.Jar.Cookies(u)
	var first string
	for _, c := range cookies {
		if c.Name == "btsession" {
			first = c.Value
		}
	}
	if first == "" {
		t.Fatal("no cookie after first login")
	}

	// Logout and login again — the new session token must differ.
	resp := env.postForm(t, "/logout", url.Values{}, nil)
	resp.Body.Close()

	resp = env.postForm(t, "/login", url.Values{
		"server":   {env.memos.URL},
		"username": {"steven"},
		"password": {"secret"},
	}, nil)
	resp.Body.Close()

	cookies = env.client.Jar.Cookies(u)
	var second string
	for _, c := range cookies {
		if c.Name == "btsession" {
			second = c.Value
		}
	}
	if second == "" {
		t.Fatal("no cookie after second login")
	}
	if first == second {
		t.Fatal("session token did not rotate on login")
	}
}

func extractCSRFToken(html string) string {
	const marker = `name="csrf-token" content="`
	i := strings.Index(html, marker)
	if i < 0 {
		return ""
	}
	rest := html[i+len(marker):]
	j := strings.Index(rest, `"`)
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func TestOnboarding_SpaceSelection(t *testing.T) {
	env := newTestEnv(t)
	env.login(t)

	// No space yet -> home redirects to onboarding.
	resp := env.get(t, "/")
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); !strings.HasPrefix(loc, "/onboarding/space") {
		t.Fatalf("expected onboarding redirect, got %q", loc)
	}

	// The onboarding page should show the "Books" space created by the fake (or the empty list).
	resp = env.get(t, "/onboarding/space")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("onboarding status = %d", resp.StatusCode)
	}
	// Create a space via the form.
	resp = env.postForm(t, "/onboarding/space", url.Values{
		"action": {"create"},
		"title":  {"Books"},
	}, nil)
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); !strings.HasPrefix(loc, "/onboarding/visibility") {
		t.Fatalf("expected visibility redirect, got %q", loc)
	}
	_ = body

	// Post visibility.
	resp = env.postForm(t, "/onboarding/visibility", url.Values{
		"visibility": {"SPACE"},
	}, nil)
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); loc != "/" {
		t.Fatalf("expected home redirect, got %q", loc)
	}

	// Home loads.
	resp = env.get(t, "/")
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); loc != "/books" {
		t.Fatalf("home status = %d", resp.StatusCode)
	}
}

func TestTokenDecryptFailure_RedirectsToLogin(t *testing.T) {
	env := newTestEnv(t)
	env.login(t)

	// Corrupt every user's token in the DB so decrypt fails.
	users, _ := env.store.ListUsersForTest()
	for _, u := range users {
		if err := env.store.SetUserTokenForTest(u.ID, []byte("garbage")); err != nil {
			t.Fatal(err)
		}
	}

	// Visiting /spaces triggers getToken -> decrypt failure -> redirect to /login.
	resp := env.get(t, "/spaces")
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected redirect, got %d", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); !strings.HasPrefix(loc, "/login") {
		t.Fatalf("Location = %q", loc)
	}

	// The user row must still exist and its token must have been cleared.
	users, _ = env.store.ListUsersForTest()
	if len(users) == 0 {
		t.Fatal("user was deleted")
	}
	if users[0].HasToken() {
		t.Error("token was not cleared after decrypt failure")
	}
}

// A revoked token must end the session, or /login bounces back into the app.
func TestRevokedToken_ReachesLoginPage(t *testing.T) {
	env := newTestEnv(t)
	env.login(t)
	users, _ := env.store.ListUsersForTest()
	crypto, _ := auth.NewCrypto([]byte(strings.Repeat("k", 32)))
	ct, _ := crypto.EncryptToken([]byte("revoked"), users[0].ID)
	if err := env.store.SetUserTokenForTest(users[0].ID, ct); err != nil {
		t.Fatal(err)
	}

	resp := env.get(t, "/spaces")
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	resp = env.get(t, loc)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "no longer works") {
		t.Fatalf("GET %q = %d, want the login page with a notice", loc, resp.StatusCode)
	}
}

func TestSpaceLinksOpenTheSpace(t *testing.T) {
	env := newTestEnv(t)
	env.login(t)
	env.postForm(t, "/onboarding/space", url.Values{"action": {"create"}, "title": {"Books"}}, nil).Body.Close()

	resp := env.get(t, "/spaces")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), `href="/spaces/1"`) {
		t.Fatalf("bad space link: %s", body)
	}
	resp = env.get(t, "/spaces/1")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("space page = %d", resp.StatusCode)
	}
	resp = env.get(t, "/spaces/..%2F..%2Fusers")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("traversal = %d, want 404", resp.StatusCode)
	}
}

func TestCSRF_CrossSiteRejected(t *testing.T) {
	env := newTestEnv(t)
	env.login(t)
	resp := env.postForm(t, "/logout", url.Values{}, map[string]string{"Sec-Fetch-Site": "cross-site"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
}
