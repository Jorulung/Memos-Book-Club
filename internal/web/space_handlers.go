package web

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"memos-book-club/internal/memos"
)

// onboarding: pick or create a space
func (s *Server) handleOnboardingSpacePage(w http.ResponseWriter, r *http.Request) {
	tok, user, ok := s.userToken(w, r)
	if !ok {
		return
	}
	spaces, err := s.memosFor(user).ListSpaces(r.Context(), tok)
	if err != nil {
		s.handleMemosError(w, r, err)
		return
	}
	s.render(w, r, "onboarding-space", pageData{
		Title: "Choose a space",
		Data: map[string]any{
			"Spaces":  spaces,
			"Current": user.Space,
		},
	})
}

func (s *Server) handleOnboardingSpacePost(w http.ResponseWriter, r *http.Request) {
	tok, user, ok := s.userToken(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Could not read form.")
		return
	}

	action := r.PostFormValue("action")
	switch action {
	case "select":
		space := strings.TrimSpace(r.PostFormValue("space"))
		if space == "" {
			s.renderError(w, r, http.StatusBadRequest, "No space selected.")
			return
		}
		// Accept only a space Memos says this user belongs to.
		mine, err := s.memosFor(user).ListSpaces(r.Context(), tok)
		if err != nil {
			s.handleMemosError(w, r, err)
			return
		}
		if !slices.ContainsFunc(mine, func(sp memos.Space) bool { return sp.Name == space }) {
			s.renderError(w, r, http.StatusBadRequest, "Unknown space.")
			return
		}
		if err := s.store.SetUserSpace(r.Context(), user.ID, space); err != nil {
			s.logger.Error("set space", "err", err)
			s.renderError(w, r, http.StatusInternalServerError, "Could not save space.")
			return
		}
		http.Redirect(w, r, "/onboarding/visibility", http.StatusSeeOther)
	case "create":
		title := strings.TrimSpace(r.PostFormValue("title"))
		if title == "" {
			title = "Books"
		}
		if len(title) > 200 {
			s.renderError(w, r, http.StatusBadRequest, "Title too long.")
			return
		}
		desc := strings.TrimSpace(r.PostFormValue("description"))
		if len(desc) > 2000 {
			s.renderError(w, r, http.StatusBadRequest, "Description too long.")
			return
		}
		// Reuse if a space with the same title already exists.
		existing, err := s.memosFor(user).ListSpaces(r.Context(), tok)
		if err != nil {
			s.handleMemosError(w, r, err)
			return
		}
		for _, sp := range existing {
			if strings.EqualFold(sp.Title, title) {
				if err := s.store.SetUserSpace(r.Context(), user.ID, sp.Name); err != nil {
					s.logger.Error("set space", "err", err)
					s.renderError(w, r, http.StatusInternalServerError, "Could not save space.")
					return
				}
				http.Redirect(w, r, "/onboarding/visibility", http.StatusSeeOther)
				return
			}
		}
		sp, err := s.memosFor(user).CreateSpace(r.Context(), tok, title, desc)
		if err != nil {
			s.handleMemosError(w, r, err)
			return
		}
		if err := s.store.SetUserSpace(r.Context(), user.ID, sp.Name); err != nil {
			s.logger.Error("set space", "err", err)
			s.renderError(w, r, http.StatusInternalServerError, "Could not save space.")
			return
		}
		http.Redirect(w, r, "/onboarding/visibility", http.StatusSeeOther)
	default:
		s.renderError(w, r, http.StatusBadRequest, "Unknown action.")
	}
}

func (s *Server) handleOnboardingVisibilityPage(w http.ResponseWriter, r *http.Request) {
	user := userFromCtx(r.Context())
	if user == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	s.render(w, r, "onboarding-visibility", pageData{
		Title: "Choose visibility",
		Data: map[string]any{
			"Current": user.Visibility,
		},
	})
}

func (s *Server) handleOnboardingVisibilityPost(w http.ResponseWriter, r *http.Request) {
	user := userFromCtx(r.Context())
	if user == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Could not read form.")
		return
	}
	v := strings.ToUpper(strings.TrimSpace(r.PostFormValue("visibility")))
	switch v {
	case "SPACE", "PRIVATE", "PROTECTED", "PUBLIC":
	default:
		s.renderError(w, r, http.StatusBadRequest, "Invalid visibility.")
		return
	}
	if err := s.store.SetUserVisibility(r.Context(), user.ID, v); err != nil {
		s.logger.Error("set visibility", "err", err)
		s.renderError(w, r, http.StatusInternalServerError, "Could not save visibility.")
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// spaces listing and detail (Phase 2.6)
func (s *Server) handleSpacesList(w http.ResponseWriter, r *http.Request) {
	tok, user, ok := s.userToken(w, r)
	if !ok {
		return
	}
	spaces, err := s.memosFor(user).ListSpaces(r.Context(), tok)
	if err != nil {
		s.handleMemosError(w, r, err)
		return
	}
	s.render(w, r, "spaces", pageData{
		Title: "Spaces",
		Data:  map[string]any{"Spaces": spaces, "Current": user.Space},
	})
}

// spaceIDPattern is Memos' space ID rule. Checking it stops a crafted path
// segment (such as an encoded "../") from reaching another API route.
var spaceIDPattern = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,34}[a-zA-Z0-9])?$`)

func (s *Server) spaceName(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !spaceIDPattern.MatchString(id) {
		s.renderError(w, r, http.StatusNotFound, "Space not found.")
		return "", false
	}
	return "spaces/" + id, true
}

func (s *Server) handleSpaceDetail(w http.ResponseWriter, r *http.Request) {
	tok, user, ok := s.userToken(w, r)
	if !ok {
		return
	}
	name, ok := s.spaceName(w, r)
	if !ok {
		return
	}
	sp, err := s.memosFor(user).GetSpace(r.Context(), tok, name)
	if err != nil {
		s.handleMemosError(w, r, err)
		return
	}
	members, err := s.memosFor(user).ListMembers(r.Context(), tok, name)
	if errors.Is(err, memos.ErrUnauthorized) {
		s.handleMemosError(w, r, err)
		return
	}
	s.render(w, r, "space-detail", pageData{
		Title: sp.Title,
		Data: map[string]any{
			"Space":         sp,
			"Members":       members,
			"MembersFailed": err != nil,
			"Admin":         sp.CurrentUserRole == "ADMIN",
			"Selected":      sp.Name == user.Space,
		},
	})
}

func (s *Server) handleSpaceUpdate(w http.ResponseWriter, r *http.Request) {
	tok, user, ok := s.userToken(w, r)
	if !ok {
		return
	}
	name, ok := s.spaceName(w, r)
	if !ok {
		return
	}
	title := strings.TrimSpace(r.PostFormValue("title"))
	desc := strings.TrimSpace(r.PostFormValue("description"))
	if title == "" || len(title) > 200 || len(desc) > 2000 {
		s.renderError(w, r, http.StatusBadRequest, "Title is required; title and description have length limits.")
		return
	}
	if _, err := s.memosFor(user).PatchSpace(r.Context(), tok, name, title, desc); err != nil {
		s.handleMemosError(w, r, err)
		return
	}
	http.Redirect(w, r, "/spaces", http.StatusSeeOther)
}

func (s *Server) handleSpaceSelect(w http.ResponseWriter, r *http.Request) {
	tok, user, ok := s.userToken(w, r)
	if !ok {
		return
	}
	name, ok := s.spaceName(w, r)
	if !ok {
		return
	}
	// GetSpace succeeds only for members.
	if _, err := s.memosFor(user).GetSpace(r.Context(), tok, name); err != nil {
		s.handleMemosError(w, r, err)
		return
	}
	if err := s.store.SetUserSpace(r.Context(), user.ID, name); err != nil {
		s.logger.Error("set space", "err", err)
		s.renderError(w, r, http.StatusInternalServerError, "Could not save space.")
		return
	}
	http.Redirect(w, r, "/spaces", http.StatusSeeOther)
}

func (s *Server) handleMemosError(w http.ResponseWriter, r *http.Request, err error) {
	var es *memos.ErrStatus
	switch {
	case errors.Is(err, memos.ErrUnauthorized):
		// Per spec, token expiry sends the user back to login without losing data.
		s.disconnected(w, r, userFromCtx(r.Context()).ID)
	case errors.As(err, &es) && es.Code == http.StatusNotFound:
		s.renderError(w, r, http.StatusNotFound, "Space not found, or you are no longer a member.")
	case errors.As(err, &es) && es.Code == http.StatusForbidden:
		s.renderError(w, r, http.StatusForbidden, "You no longer have access to this space.")
	case errors.As(err, &es) && es.Code == http.StatusRequestEntityTooLarge:
		s.renderError(w, r, http.StatusRequestEntityTooLarge, "The memo is too long.")
	default:
		s.logger.Error("memos", "err", err)
		s.renderError(w, r, http.StatusBadGateway, "Could not reach Memos.")
	}
}
