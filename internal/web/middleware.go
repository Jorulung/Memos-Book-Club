package web

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"memos-book-club/internal/store"
)

type ctxKey int

const (
	ctxSession ctxKey = iota
	ctxUser
)

func (s *Server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.logger.Error("panic", "err", fmt.Sprint(rec), "stack", string(debug.Stack()))
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(ww, r)
		// Never log request bodies, tokens, or cookies.
		s.logger.Info("http",
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.status,
			"dur_ms", time.Since(start).Milliseconds(),
		)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *Server) headersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(self), microphone=(), geolocation=()")
		// CSP per spec. `style-src 'unsafe-inline'` is allowed for now to keep
		// small inline styles working; tighten once CSS is fully externalized.
		h.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
				"img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; "+
				"form-action 'self'; frame-ancestors 'self'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) maxBodyMiddleware(limit int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				n := limit
				if r.URL.Path == "/import" {
					n = maxImport + 1<<16 // the file plus form overhead
				}
				r.Body = http.MaxBytesReader(w, r.Body, n)
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *Server) sessionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(s.cookieName(r))
		if err != nil || c.Value == "" || r.URL.Path == "/healthz" || strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		sess, err := s.store.LookupSession(r.Context(), hashSessionToken(c.Value))
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		user, err := s.store.GetUser(r.Context(), sess.UserID)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		// Renew the cookie along with the row, or the browser drops it 30 days
		// after login however often it is used.
		if isSafeMethod(r.Method) {
			s.setSessionCookie(w, r, c.Value, int(time.Until(sess.ExpiresAt).Seconds()))
		}
		ctx := context.WithValue(r.Context(), ctxSession, sess)
		ctx = context.WithValue(ctx, ctxUser, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// csrfMiddleware protects state-changing requests. Browsers are judged by
// Sec-Fetch-Site and Origin. CrossOriginProtection lets a request with neither
// header through, so those must present the per-session token instead.
func (s *Server) csrfMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isSafeMethod(r.Method) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("Sec-Fetch-Site") != "" || r.Header.Get("Origin") != "" {
			if s.csrf.Check(r) == nil {
				next.ServeHTTP(w, r)
				return
			}
		} else if sess := sessionFromCtx(r.Context()); sess != nil {
			token := r.Header.Get("X-CSRF-Token")
			if token == "" {
				token = r.PostFormValue("_token")
			}
			if subtle.ConstantTimeCompare([]byte(token), []byte(s.crypto.CSRFToken(sess.IDHash))) == 1 {
				next.ServeHTTP(w, r)
				return
			}
		}
		http.Error(w, "Forbidden", http.StatusForbidden)
	})
}

func isSafeMethod(m string) bool {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return false
}

func sessionFromCtx(ctx context.Context) *store.Session {
	if v, ok := ctx.Value(ctxSession).(*store.Session); ok {
		return v
	}
	return nil
}

func userFromCtx(ctx context.Context) *store.User {
	if v, ok := ctx.Value(ctxUser).(*store.User); ok {
		return v
	}
	return nil
}

// secure reports whether cookies for this request are HTTPS-only. In automatic
// mode X-Forwarded-Proto is believed from any peer: it only affects the cookies
// of the request that carries it.
func (s *Server) secure(r *http.Request) bool {
	if !s.cfg.CookieAuto {
		return s.cfg.CookieSecure
	}
	proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return r.TLS != nil || strings.EqualFold(strings.TrimSpace(proto), "https")
}

func (s *Server) cookieName(r *http.Request) string {
	if s.secure(r) {
		return "__Host-btsession"
	}
	return "btsession"
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if sessionFromCtx(r.Context()) == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		s.noteTimeZone(r)
		next(w, r)
	}
}

// noteTimeZone stores the browser's time zone, set by app.js.
func (s *Server) noteTimeZone(r *http.Request) {
	user := userFromCtx(r.Context())
	c, err := r.Cookie("tz")
	if user == nil || err != nil || c.Value == user.TZ || c.Value == "" || c.Value == "Local" || len(c.Value) > 64 {
		return
	}
	if _, err := time.LoadLocation(c.Value); err != nil {
		return
	}
	if err := s.store.SetUserTZ(r.Context(), user.ID, c.Value); err == nil {
		user.TZ = c.Value
	}
}

// currentCSRF returns the CSRF token for the current session, or "".
func (s *Server) currentCSRF(r *http.Request) string {
	if sess := sessionFromCtx(r.Context()); sess != nil {
		return s.crypto.CSRFToken(sess.IDHash)
	}
	return ""
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName(r),
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.secure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}
