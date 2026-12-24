package web

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"memos-book-club/internal/books"
)

var themes = []string{"System", "Light", "Dark", "Paper"}

// theme is a per-device choice kept in a cookie. "" follows the system.
func theme(r *http.Request) string {
	c, err := r.Cookie("theme")
	if err != nil || c.Value == "system" || !slices.Contains(themes, c.Value) {
		return ""
	}
	return c.Value
}

var (
	visibilities = []string{"Space", "Private", "Protected", "Public"}
	syncChoices  = []int{5, 15, 30, 60, 0} // minutes; 0 is off
)

// lookupCtx adds the user's own Google Books key, if they saved one.
func (s *Server) lookupCtx(r *http.Request) context.Context {
	u := userFromCtx(r.Context())
	if u == nil || len(u.GoogleKeyEncrypted) == 0 {
		return r.Context()
	}
	key, err := s.crypto.DecryptToken(u.GoogleKeyEncrypted, u.ID)
	if err != nil {
		return r.Context()
	}
	return books.WithGoogleKey(r.Context(), string(key))
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	cur := theme(r)
	if cur == "" {
		cur = "system"
	}
	u := userFromCtx(r.Context())
	s.render(w, r, "settings", pageData{Title: "Settings", Data: map[string]any{
		"Themes": themes, "Theme": cur, "WantList": u.WantListEnabled,
		"Visibilities": visibilities, "Visibility": u.Visibility,
		"HasGoogleKey": len(u.GoogleKeyEncrypted) > 0,
		"Live":         u.LiveUpdates, "SyncChoices": syncChoices, "SyncMinutes": u.SyncMinutes}})
}

func (s *Server) handleSettingsSave(w http.ResponseWriter, r *http.Request) {
	u := userFromCtx(r.Context())
	fail := func(err error) {
		s.logger.Error("save settings", "err", err)
		s.renderError(w, r, http.StatusInternalServerError, "Could not save settings.")
	}
	if v := r.FormValue("theme"); slices.Contains(themes, v) {
		http.SetCookie(w, &http.Cookie{Name: "theme", Value: v, Path: "/", MaxAge: 365 * 24 * 3600,
			HttpOnly: true, Secure: s.secure(r), SameSite: http.SameSiteLaxMode})
	}
	if v := r.FormValue("visibility"); slices.Contains(visibilities, v) {
		if err := s.store.SetUserVisibility(r.Context(), u.ID, v); err != nil {
			fail(err)
			return
		}
	}

	// The saved key is never sent back, so an empty field keeps it.
	key := strings.TrimSpace(r.PostFormValue("google_key"))
	if remove := r.PostFormValue("remove_google_key") != ""; remove || key != "" {
		var ct []byte
		if !remove {
			var err error
			if ct, err = s.crypto.EncryptToken([]byte(key), u.ID); err != nil {
				fail(err)
				return
			}
		}
		if err := s.store.SetGoogleKey(r.Context(), u.ID, ct); err != nil {
			fail(err)
			return
		}
	}

	minutes, err := strconv.Atoi(r.FormValue("sync_minutes"))
	if err != nil || !slices.Contains(syncChoices, minutes) {
		minutes = u.SyncMinutes
	}
	live := r.FormValue("live_updates") != ""
	if err := s.store.SetSyncSettings(r.Context(), u.ID, live, minutes); err != nil {
		fail(err)
		return
	}
	if !live {
		s.stopLive(u.ID)
	}

	on := r.FormValue("want_list") != ""
	if err := s.store.SetWantListEnabled(r.Context(), u.ID, on); err != nil {
		fail(err)
		return
	}
	if on {
		s.queueList(u.ID)
	}
	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}
