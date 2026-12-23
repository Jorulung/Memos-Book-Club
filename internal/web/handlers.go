package web

import (
	"context"
	"errors"
	"net/http"
	"net/netip"

	"memos-book-club/internal/auth"
	"memos-book-club/internal/config"
	"memos-book-club/internal/memos"
	"memos-book-club/internal/store"
)

var (
	errNoToken        = errors.New("no token")
	errTokenUndecrypt = errors.New("token undecryptable")
)

func (s *Server) routes(mux *http.ServeMux) {
	mux.Handle("GET /static/", s.staticHandler())
	mux.HandleFunc("GET /healthz", s.handleHealthz)

	mux.HandleFunc("GET /login", s.handleLoginPage)
	mux.HandleFunc("POST /login", s.handleLoginPost)
	mux.HandleFunc("POST /login/token", s.handleLoginToken)
	mux.HandleFunc("POST /logout", s.handleLogout)
	mux.HandleFunc("POST /disconnect", s.requireAuth(s.handleDisconnect))

	mux.HandleFunc("GET /{$}", s.requireAuth(s.handleHome))

	mux.HandleFunc("GET /onboarding/space", s.requireAuth(s.handleOnboardingSpacePage))
	mux.HandleFunc("POST /onboarding/space", s.requireAuth(s.handleOnboardingSpacePost))
	mux.HandleFunc("GET /onboarding/visibility", s.requireAuth(s.handleOnboardingVisibilityPage))
	mux.HandleFunc("POST /onboarding/visibility", s.requireAuth(s.handleOnboardingVisibilityPost))

	s.bookRoutes(mux)

	mux.HandleFunc("GET /spaces", s.requireAuth(s.handleSpacesList))
	mux.HandleFunc("GET /spaces/{id}", s.requireAuth(s.handleSpaceDetail))
	mux.HandleFunc("POST /spaces/{id}", s.requireAuth(s.handleSpaceUpdate))
	mux.HandleFunc("POST /spaces/{id}/select", s.requireAuth(s.handleSpaceSelect))
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("unhealthy\n"))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

// getToken returns the decrypted bearer token for the current user.
// If decryption fails, the token is cleared and errTokenUndecrypt returned.
func (s *Server) getToken(ctx context.Context, user *store.User) (string, error) {
	// The allowlist may have changed since this account signed in.
	if !user.HasToken() || !s.cfg.ServerAllowed(user.Server) {
		return "", errNoToken
	}
	pt, err := s.crypto.DecryptToken(user.TokenEncrypted, user.ID)
	if err != nil {
		// Per spec 1.9: clear the token, mark disconnected, redirect to login.
		_ = s.store.ClearUserToken(ctx, user.ID)
		return "", errTokenUndecrypt
	}
	return string(pt), nil
}

// memosFor returns a client for the user's server. Callers must hold a token
// from getToken, which only succeeds for a valid, allowed server.
func (s *Server) memosFor(user *store.User) *memos.Client {
	c, err := memos.NewClient(user.Server, nil)
	if err != nil {
		panic(err) // unreachable: servers are normalized before they are stored
	}
	return c
}

// issueSession rotates any existing session and sets the new cookie.
func (s *Server) issueSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	// Delete any existing session (fixation defence).
	if cookie, err := r.Cookie(s.cookieName(r)); err == nil && cookie.Value != "" {
		_ = s.store.DeleteSession(r.Context(), hashSessionToken(cookie.Value))
	}

	raw, hash, err := auth.NewSessionToken()
	if err != nil {
		return err
	}
	if err := s.store.CreateSession(r.Context(), hash, userID); err != nil {
		return err
	}
	s.setSessionCookie(w, r, raw, int(store.SlidingExpiry.Seconds()))
	return nil
}

// userToken returns the signed-in user's Memos token. Without a usable token
// the session is ended and the browser sent to the login page.
func (s *Server) userToken(w http.ResponseWriter, r *http.Request) (string, *store.User, bool) {
	user := userFromCtx(r.Context())
	tok, err := s.getToken(r.Context(), user)
	if err != nil {
		s.disconnected(w, r, user.ID)
		return "", nil, false
	}
	return tok, user, true
}

// disconnected handles a revoked, expired or unreadable token. Keeping the
// session would bounce /login straight back to the app, so end it. Books stay.
func (s *Server) disconnected(w http.ResponseWriter, r *http.Request, userID int64) {
	if err := s.store.ClearUserToken(r.Context(), userID); err != nil {
		s.logger.Error("clear token", "err", err)
	}
	if err := s.store.DeleteSessionsForUser(r.Context(), userID); err != nil {
		s.logger.Error("delete sessions", "err", err)
	}
	s.setSessionCookie(w, r, "", -1)
	http.Redirect(w, r, "/login?expired=1", http.StatusSeeOther)
}

func hashSessionToken(raw string) string {
	return auth.HashSessionToken(raw)
}

// handleLoginResult routes the user after successful login:
// space is set -> / ; otherwise -> /onboarding/space.
func (s *Server) handleLoginResult(w http.ResponseWriter, r *http.Request, user *store.User) {
	if user.Space == "" {
		http.Redirect(w, r, "/onboarding/space", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// plainHTTPWarning returns a message to show when the cookie is secure and the
// request is plain HTTP with no trusted proxy. Returns "" if not applicable.
func (s *Server) plainHTTPWarning(r *http.Request) string {
	if s.cfg.CookieAuto && !s.secure(r) {
		return "This connection is not encrypted. Your password or token can be read on the network."
	}
	if !s.cfg.CookieSecure || r.TLS != nil {
		return ""
	}
	// Check X-Forwarded-Proto only if the peer is a trusted proxy.
	if r.Header.Get("X-Forwarded-Proto") == "https" && s.isTrustedProxy(r) {
		return ""
	}
	return "You are serving over plain HTTP with COOKIE_SECURE=true, so sign-in will not stick. " +
		"Set COOKIE_SECURE=false for local testing or terminate TLS in front of the app."
}

func (s *Server) isTrustedProxy(r *http.Request) bool {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	addr := peer.Addr().Unmap()
	for _, entry := range s.cfg.TrustedProxyCIDRs {
		if p, err := config.ParseProxy(entry); err == nil && p.Contains(addr) {
			return true
		}
	}
	return false
}
