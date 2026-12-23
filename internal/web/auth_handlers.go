package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"memos-book-club/internal/config"
	"memos-book-club/internal/memos"
	"memos-book-club/internal/store"
)

// loginNotices are the fixed messages /login can show after a redirect.
var loginNotices = []struct{ key, value, msg string }{
	{"expired", "1", "Your Memos access token no longer works. Sign in again; your books are safe."},
	{"disconnected", "1", "Disconnected from Memos."},
	{"disconnected", "kept", "Disconnected. The token you pasted was not revoked; delete it in Memos if you no longer need it."},
	{"disconnected", "warn", "Disconnected, but Memos did not confirm the token was revoked. Delete it in Memos settings."},
}

const serverCookie = "memos_server"

// loginServer reads the server field. An empty message means it is usable.
func (s *Server) loginServer(r *http.Request) (string, string) {
	server, err := config.NormalizeServerURL(r.PostFormValue("server"))
	if err != nil {
		return "", "Enter your Memos server address, such as https://memos.example.com."
	}
	if !s.cfg.ServerAllowed(server) {
		return "", "That Memos server is not allowed here."
	}
	return server, ""
}

// rememberServer pre-fills the field next time.
func (s *Server) rememberServer(w http.ResponseWriter, r *http.Request, server string) {
	http.SetCookie(w, &http.Cookie{Name: serverCookie, Value: url.QueryEscape(server), Path: "/",
		MaxAge: 365 * 24 * 3600, HttpOnly: true, Secure: s.secure(r), SameSite: http.SameSiteLaxMode})
}

func (s *Server) renderLogin(w http.ResponseWriter, r *http.Request, status int, msg string, isError bool) {
	server := r.PostFormValue("server")
	if server == "" {
		if c, err := r.Cookie(serverCookie); err == nil {
			server, _ = url.QueryUnescape(c.Value)
		}
	}
	if server == "" {
		server = s.cfg.MemosURL
	}
	s.renderStatus(w, r, status, "login", pageData{
		Title: "Sign in",
		Data: map[string]any{
			"Server":     server,
			"Flash":      msg,
			"FlashError": isError,
			"Warning":    s.plainHTTPWarning(r),
		},
	})
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	// If already logged in, redirect.
	if sessionFromCtx(r.Context()) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	msg := ""
	for _, n := range loginNotices {
		if r.URL.Query().Get(n.key) == n.value {
			msg = n.msg
		}
	}
	s.renderLogin(w, r, http.StatusOK, msg, false)
}

func (s *Server) tooMany(w http.ResponseWriter, r *http.Request, retry time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int(retry.Seconds()))))
	s.renderError(w, r, http.StatusTooManyRequests, "Too many attempts. Try again later.")
}

func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Could not read form.")
		return
	}

	username := strings.TrimSpace(r.PostFormValue("username"))
	password := r.PostFormValue("password")

	if username == "" || password == "" {
		s.renderLogin(w, r, http.StatusOK, "Please enter a username and password.", true)
		return
	}
	server, problem := s.loginServer(r)
	if problem != "" {
		s.renderLogin(w, r, http.StatusOK, problem, true)
		return
	}
	mc, err := memos.NewClient(server, nil)
	if err != nil {
		s.renderLogin(w, r, http.StatusOK, "That server address is not valid.", true)
		return
	}

	// Rate limit (global backstop first).
	if !s.passwordLimiter.ReserveGlobal() {
		s.tooMany(w, r, time.Minute)
		return
	}
	key := server + " " + strings.ToLower(username)
	if !s.passwordLimiter.ReserveUser(key) {
		s.tooMany(w, r, s.passwordLimiter.RetryAfter(key))
		return
	}

	// Authenticate against Memos.
	userRes, accessTok, err := mc.SignIn(r.Context(), username, password)
	if errors.Is(err, memos.ErrUnauthorized) {
		// Never reveal whether the username exists. The reservation stays.
		s.renderLogin(w, r, http.StatusOK,
			"Invalid credentials. If password sign-in is disabled in Memos, use a token.", true)
		return
	}
	if err != nil {
		// Memos never judged the password, so this is not a failed attempt.
		s.passwordLimiter.ReleaseUser(key)
		s.logger.Error("memos signin", "err", err)
		s.renderLogin(w, r, http.StatusBadGateway,
			"Memos could not complete the sign-in. Try again shortly, or use a token.", true)
		return
	}
	s.passwordLimiter.ClearUser(key)

	// Find or create the local user.
	localUser, err := s.store.UpsertUser(r.Context(), server, userRes.Name)
	if err != nil {
		s.logger.Error("upsert user", "err", err)
		s.renderError(w, r, http.StatusInternalServerError, "Could not sign in.")
		return
	}

	// Try to reuse an existing token.
	tokenOK := false
	if localUser.HasToken() {
		if tok, err := s.getToken(r.Context(), localUser); err == nil {
			if me, err := mc.Me(r.Context(), tok); err == nil && me.Name == userRes.Name {
				tokenOK = true
			}
		}
	}
	if !tokenOK {
		pat, err := mc.CreatePAT(r.Context(), accessTok, userRes.Name, "Memos Book Club")
		if err != nil {
			s.logger.Error("create PAT", "err", err)
			s.renderError(w, r, http.StatusBadGateway, "Could not create access token.")
			return
		}
		ct, err := s.crypto.EncryptToken([]byte(pat.Token), localUser.ID)
		if err != nil {
			s.logger.Error("encrypt token", "err", err)
			s.renderError(w, r, http.StatusInternalServerError, "Could not store access token.")
			return
		}
		if err := s.store.SetUserToken(r.Context(), localUser.ID, ct, pat.Name, true); err != nil {
			s.logger.Error("set user token", "err", err)
			s.renderError(w, r, http.StatusInternalServerError, "Could not store access token.")
			return
		}
	}

	if err := s.issueSession(w, r, localUser.ID); err != nil {
		s.logger.Error("issue session", "err", err)
		s.renderError(w, r, http.StatusInternalServerError, "Could not create session.")
		return
	}
	s.rememberServer(w, r, server)
	s.handleLoginResult(w, r, localUser)
}

func (s *Server) handleLoginToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Could not read form.")
		return
	}
	token := strings.TrimSpace(r.PostFormValue("token"))
	if token == "" {
		s.renderLogin(w, r, http.StatusOK, "Please paste a personal access token.", true)
		return
	}
	server, problem := s.loginServer(r)
	if problem != "" {
		s.renderLogin(w, r, http.StatusOK, problem, true)
		return
	}
	mc, err := memos.NewClient(server, nil)
	if err != nil {
		s.renderLogin(w, r, http.StatusOK, "That server address is not valid.", true)
		return
	}
	if !s.tokenLimiter.ReserveGlobal() {
		s.tooMany(w, r, time.Minute)
		return
	}

	me, err := mc.Me(r.Context(), token)
	if errors.Is(err, memos.ErrUnauthorized) {
		s.renderLogin(w, r, http.StatusOK, "That token is not valid.", true)
		return
	}
	if err != nil {
		s.logger.Error("memos me", "err", err)
		s.renderLogin(w, r, http.StatusBadGateway, "Could not reach Memos. Try again shortly.", true)
		return
	}

	localUser, err := s.store.UpsertUser(r.Context(), server, me.Name)
	if err != nil {
		s.logger.Error("upsert user", "err", err)
		s.renderError(w, r, http.StatusInternalServerError, "Could not sign in.")
		return
	}
	// Do not orphan a token this app created earlier.
	if localUser.AppCreatedToken && localUser.TokenName != "" {
		if old, err := s.getToken(r.Context(), localUser); err == nil && old != token {
			if err := mc.RevokePAT(r.Context(), token, localUser.TokenName); err != nil {
				s.logger.Warn("could not revoke replaced token", "user_id", localUser.ID)
			}
		}
	}
	ct, err := s.crypto.EncryptToken([]byte(token), localUser.ID)
	if err != nil {
		s.logger.Error("encrypt token", "err", err)
		s.renderError(w, r, http.StatusInternalServerError, "Could not store token.")
		return
	}
	if err := s.store.SetUserToken(r.Context(), localUser.ID, ct, "", false); err != nil {
		s.logger.Error("set user token", "err", err)
		s.renderError(w, r, http.StatusInternalServerError, "Could not store token.")
		return
	}
	if err := s.issueSession(w, r, localUser.ID); err != nil {
		s.logger.Error("issue session", "err", err)
		s.renderError(w, r, http.StatusInternalServerError, "Could not create session.")
		return
	}
	s.rememberServer(w, r, server)
	s.handleLoginResult(w, r, localUser)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(s.cookieName(r)); err == nil && cookie.Value != "" {
		_ = s.store.DeleteSession(r.Context(), hashSessionToken(cookie.Value))
	}
	s.setSessionCookie(w, r, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	user := userFromCtx(r.Context())

	// Only revoke a token this app created; a pasted one belongs to the user.
	result := "kept"
	if user.AppCreatedToken && user.TokenName != "" {
		result = "1"
		tok, err := s.getToken(r.Context(), user)
		if err == nil {
			err = s.memosFor(user).RevokePAT(r.Context(), tok, user.TokenName)
		}
		if err != nil {
			result = "warn"
			s.logger.Warn("token revocation failed; local token cleared", "user_id", user.ID)
		}
	}
	// Always clear the token locally, even if revocation failed.
	if err := s.store.ClearUserToken(r.Context(), user.ID); err != nil {
		s.logger.Error("clear token", "err", err)
	}
	// End all sessions for this user (Disconnect is a stronger action than logout).
	_ = s.store.DeleteSessionsForUser(r.Context(), user.ID)
	s.setSessionCookie(w, r, "", -1)
	http.Redirect(w, r, "/login?disconnected="+result, http.StatusSeeOther)
}

// handleHome is the authenticated landing page.
func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	user := userFromCtx(r.Context())
	if user == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if user.Space == "" {
		http.Redirect(w, r, "/onboarding/space", http.StatusSeeOther)
		return
	}
	s.render(w, r, "home", pageData{
		Title: "Home",
		Data: map[string]any{
			"Space":      s.spaceTitle(r, user),
			"AppToken":   user.AppCreatedToken,
			"Visibility": user.Visibility,
		},
	})
}

// spaceTitle shows the space's name when Memos answers, else its resource ID.
func (s *Server) spaceTitle(r *http.Request, user *store.User) string {
	if tok, err := s.getToken(r.Context(), user); err == nil {
		if sp, err := s.memosFor(user).GetSpace(r.Context(), tok, user.Space); err == nil {
			return sp.Title
		}
	}
	return user.Space
}
