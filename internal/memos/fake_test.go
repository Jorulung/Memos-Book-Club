package memos_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"memos-book-club/internal/memos"
)

// fakeMemos is a minimal in-memory implementation of the Memos API surface
// used in Phase 1-2 tests.
type fakeMemos struct {
	mu             sync.Mutex
	users          map[string]*fakeUser // username -> user
	tokens         map[string]string    // token -> user resource name
	patSeq         int
	signin         int
	spaces         map[string]*memos.Space
	spaceSeq       int
	lastSignInBody map[string]any
}

type fakeUser struct {
	Name     string
	Username string
	Password string
	Role     string
}

func newFakeMemos() *fakeMemos {
	f := &fakeMemos{
		users:  map[string]*fakeUser{},
		tokens: map[string]string{},
		spaces: map[string]*memos.Space{},
	}
	f.AddUser("users/1", "steven", "secret", "USER")
	return f
}

func (f *fakeMemos) AddUser(resource, username, password, role string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users[username] = &fakeUser{Name: resource, Username: username, Password: password, Role: role}
}

func (f *fakeMemos) AddSpace(title, description string) *memos.Space {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.spaceSeq++
	name := fmt.Sprintf("spaces/%d", f.spaceSeq)
	sp := &memos.Space{Name: name, Title: title, Description: description}
	f.spaces[name] = sp
	return sp
}

func (f *fakeMemos) Server() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/auth/signin", f.handleSignIn)
	mux.HandleFunc("/api/auth/me", f.handleMe)
	mux.HandleFunc("/api/users/", f.handleUsers)
	mux.HandleFunc("/api/spaces", f.handleSpaces)
	mux.HandleFunc("/api/spaces/", f.handleSpace)
	return httptest.NewServer(mux)
}

func (f *fakeMemos) handleSignIn(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method", 405)
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	f.lastSignInBody = body
	f.signin++
	f.mu.Unlock()

	var creds map[string]any
	if pc, ok := body["passwordCredentials"].(map[string]any); ok {
		creds = pc
	} else {
		creds = body
	}
	username, _ := creds["username"].(string)
	password, _ := creds["password"].(string)

	f.mu.Lock()
	u := f.users[username]
	f.mu.Unlock()
	if u == nil || u.Password != password {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid credentials"})
		return
	}
	// Issue a short-lived session token that CreatePAT will accept.
	tok := fmt.Sprintf("session-for-%s-%d", u.Name, f.signin)
	f.mu.Lock()
	f.tokens[tok] = u.Name
	f.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"user":        map[string]any{"name": u.Name, "username": u.Username, "role": u.Role},
		"accessToken": tok,
	})
}

func (f *fakeMemos) handleMe(w http.ResponseWriter, r *http.Request) {
	tok := bearer(r)
	f.mu.Lock()
	userRes, ok := f.tokens[tok]
	var u *fakeUser
	if ok {
		for _, fu := range f.users {
			if fu.Name == userRes {
				u = fu
				break
			}
		}
	}
	f.mu.Unlock()
	if !ok || u == nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{
		"name": u.Name, "username": u.Username, "role": u.Role,
	}})
}

func (f *fakeMemos) handleUsers(w http.ResponseWriter, r *http.Request) {
	// Path is /api/users/1/personalAccessTokens
	rest := strings.TrimPrefix(r.URL.Path, "/api/users/")
	seg := strings.Split(rest, "/")
	if len(seg) < 2 || seg[1] != "personalAccessTokens" {
		http.NotFound(w, r)
		return
	}
	userResource := "users/" + seg[0]

	switch r.Method {
	case http.MethodPost:
		tok := bearer(r)
		f.mu.Lock()
		owner, ok := f.tokens[tok]
		if !ok || owner != userResource {
			f.mu.Unlock()
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.patSeq++
		patID := fmt.Sprintf("%d", f.patSeq)
		patToken := fmt.Sprintf("memos_pat_%s_%d", userResource, f.patSeq)
		f.tokens[patToken] = userResource
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"personalAccessToken": map[string]any{
				"name":        fmt.Sprintf("%s/personalAccessTokens/%s", userResource, patID),
				"description": body["description"],
			},
			"token": patToken,
		})
	case http.MethodDelete:
		// /api/users/1/personalAccessTokens/1
		if len(seg) < 3 {
			http.NotFound(w, r)
			return
		}
		patResource := fmt.Sprintf("%s/personalAccessTokens/%s", userResource, seg[2])
		f.mu.Lock()
		// Remove all tokens whose owner matches and drop tokens whose name references patResource.
		for t := range f.tokens {
			if strings.Contains(t, "_"+seg[2]) {
				delete(f.tokens, t)
			}
		}
		_ = patResource
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	default:
		http.Error(w, "method", 405)
	}
}

func (f *fakeMemos) handleSpaces(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/spaces" {
		f.handleSpace(w, r)
		return
	}
	tok := bearer(r)
	f.mu.Lock()
	_, ok := f.tokens[tok]
	f.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch r.Method {
	case http.MethodGet:
		f.mu.Lock()
		list := make([]*memos.Space, 0, len(f.spaces))
		for _, sp := range f.spaces {
			list = append(list, sp)
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"spaces": list})
	case http.MethodPost:
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		sp := f.AddSpace(body["title"], body["description"])
		_ = json.NewEncoder(w).Encode(sp)
	default:
		http.Error(w, "method", 405)
	}
}

func (f *fakeMemos) handleSpace(w http.ResponseWriter, r *http.Request) {
	tok := bearer(r)
	f.mu.Lock()
	_, ok := f.tokens[tok]
	f.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/")
	parts := strings.Split(rest, "/")
	if len(parts) < 2 || parts[0] != "spaces" {
		http.NotFound(w, r)
		return
	}
	name := parts[0] + "/" + parts[1]

	f.mu.Lock()
	sp, ok := f.spaces[name]
	f.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		_ = json.NewEncoder(w).Encode(sp)
	case http.MethodPatch:
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		if v, ok := body["title"]; ok {
			sp.Title = v
		}
		if v, ok := body["description"]; ok {
			sp.Description = v
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(sp)
	default:
		http.Error(w, "method", 405)
	}
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	return ""
}
