package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
	"time"

	assets "memos-book-club/web"
)

var (
	templateFS = assets.Templates
	staticFS   = assets.Static
)

type templateSet struct {
	t *template.Template
}

// cssVersion busts the browser cache when the stylesheet or a script changes.
var cssVersion = func() string {
	h := sha256.New()
	for _, name := range []string{"static/style.css", "static/app.js", "static/scan.js"} {
		b, err := staticFS.ReadFile(name)
		if err != nil {
			return ""
		}
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)[:4])
}()

// label turns a stored value into text for people: "to-read" is "To read",
// "SPACE" is "Space". Longer messages only get a capital first letter.
func label(s string) string {
	if s == "" {
		return ""
	}
	if s == strings.ToUpper(s) {
		s = strings.ToLower(s)
	}
	if s == "to-read" {
		s = "to read"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

var templateFuncs = template.FuncMap{
	"coverHash": coverHash,
	"stars": func(n int) string {
		n = min(max(n, 0), 5)
		return strings.Repeat("★", n) + strings.Repeat("☆", 5-n)
	},
	"lower":      strings.ToLower,
	"label":      label,
	"cssVersion": func() string { return cssVersion },
	// spaceID and username drop the resource prefix Memos puts on names.
	"spaceID":  func(name string) string { return strings.TrimPrefix(name, "spaces/") },
	"username": func(name string) string { return strings.TrimPrefix(name, "users/") },
	"fmtTime": func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format("2006-01-02 15:04")
	},
}

func (s *Server) loadTemplates() error {
	s.tmpls = make(map[string]*templateSet)
	pages := []string{
		"login", "onboarding-space", "onboarding-visibility",
		"spaces", "space-detail", "error",
		"add", "library", "book", "want", "settings", "import", "scan", "stats", "signout",
	}
	for _, page := range pages {
		t, err := template.New("layout.html").Funcs(templateFuncs).ParseFS(templateFS,
			"templates/layout.html",
			"templates/cover.html",
			"templates/"+page+".html",
		)
		if err != nil {
			return err
		}
		s.tmpls[page] = &templateSet{t: t}
	}
	return nil
}

type pageData struct {
	Title      string
	Theme      string
	Path       string
	CSRFToken  string
	User       any
	Flash      string
	FlashError bool
	Data       any
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, page string, data pageData) {
	s.renderStatus(w, r, http.StatusOK, page, data)
}

func (s *Server) renderStatus(w http.ResponseWriter, r *http.Request, status int, page string, data pageData) {
	data.Path = r.URL.Path
	data.Theme = theme(r)
	if data.CSRFToken == "" {
		data.CSRFToken = s.currentCSRF(r)
	}
	if user := userFromCtx(r.Context()); user != nil && data.User == nil {
		data.User = user
	}
	set, ok := s.tmpls[page]
	if !ok {
		http.Error(w, "template not found", 500)
		return
	}
	var buf bytes.Buffer
	if err := set.t.ExecuteTemplate(&buf, "layout.html", data); err != nil {
		s.logger.Error("template", "page", page, "err", err)
		http.Error(w, "internal error", 500)
		return
	}
	// Headers must be set before the status line goes out.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) staticHandler() http.Handler {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		return http.NotFoundHandler()
	}
	fileServer := http.FileServer(http.FS(sub))
	return http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Reject directory paths.
		if strings.HasSuffix(r.URL.Path, "/") || r.URL.Path == "" {
			http.NotFound(w, r)
			return
		}
		// Static assets are content-addressed enough for now; allow caching.
		w.Header().Set("Cache-Control", "public, max-age=3600")
		fileServer.ServeHTTP(w, r)
	}))
}

func (s *Server) renderError(w http.ResponseWriter, r *http.Request, status int, msg string) {
	s.renderStatus(w, r, status, "error", pageData{
		Title: "Error",
		Data: map[string]any{
			"Status":  status,
			"Message": msg,
		},
	})
}
