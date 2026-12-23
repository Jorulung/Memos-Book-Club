package web

import (
	"net/http"
	"slices"
)

var themes = []string{"system", "light", "dark", "paper"}

// theme is a per-device choice kept in a cookie. "" follows the system.
func theme(r *http.Request) string {
	c, err := r.Cookie("theme")
	if err != nil || c.Value == "system" || !slices.Contains(themes, c.Value) {
		return ""
	}
	return c.Value
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	cur := theme(r)
	if cur == "" {
		cur = "system"
	}
	s.render(w, r, "settings", pageData{Title: "Settings", Data: map[string]any{
		"Themes": themes, "Theme": cur, "WantList": userFromCtx(r.Context()).WantListEnabled}})
}

func (s *Server) handleSettingsSave(w http.ResponseWriter, r *http.Request) {
	uid := userFromCtx(r.Context()).ID
	if v := r.FormValue("theme"); slices.Contains(themes, v) {
		http.SetCookie(w, &http.Cookie{Name: "theme", Value: v, Path: "/", MaxAge: 365 * 24 * 3600,
			HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode})
	}
	on := r.FormValue("want_list") != ""
	if err := s.store.SetWantListEnabled(r.Context(), uid, on); err != nil {
		s.renderError(w, r, 500, "Could not save settings.")
		return
	}
	if on {
		s.queueList(uid)
	}
	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}
