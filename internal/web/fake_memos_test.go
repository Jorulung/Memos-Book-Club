package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"memos-book-club/internal/memos"
)

// fakeMemosForWeb is a duplicate of the memos-package fake, kept here so the
// web tests can exercise the full request stack without importing _test helpers.
type fakeMemosForWeb struct {
	memo         string
	list, listID string
	mu           sync.Mutex
	tokens       map[string]string
	patSeq       int
	signins      int
	spaces       map[string]*memos.Space
	spaceSeq     int
}

func newFakeMemosForWeb() *fakeMemosForWeb {
	return &fakeMemosForWeb{
		tokens: map[string]string{},
		spaces: map[string]*memos.Space{},
	}
}

func (f *fakeMemosForWeb) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/auth/signin", f.handleSignIn)
	mux.HandleFunc("/api/auth/me", f.handleMe)
	mux.HandleFunc("/api/users/", f.handleUsers)
	mux.HandleFunc("/api/spaces", f.handleSpaces)
	mux.HandleFunc("/api/spaces/", f.handleSpace)
	mux.HandleFunc("/api/memos", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			found := []map[string]string{}
			if f.list != "" && strings.Contains(r.URL.Query().Get("filter"), "want-to-read") {
				found = append(found, map[string]string{"name": "memos/" + f.listID, "content": f.list, "creator": "users/1"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"memos": found})
			return
		}
		var in struct{ Content string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		if strings.HasPrefix(in.Content, "## Want to Read") {
			f.list, f.listID = in.Content, r.URL.Query().Get("memoId")
		} else {
			f.memo = in.Content
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"name": "memos/" + r.URL.Query().Get("memoId")})
	})
	mux.HandleFunc("/api/memos/", func(w http.ResponseWriter, r *http.Request) {
		memo := &f.memo
		if f.listID != "" && strings.HasSuffix(r.URL.Path, "/"+f.listID) {
			memo = &f.list
		}
		if *memo == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodDelete {
			*memo = ""
			return
		}
		if r.Method == http.MethodPatch {
			var in struct{ Content string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			*memo = in.Content
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"content": *memo})
	})
	return mux
}

func (f *fakeMemosForWeb) handleSignIn(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	creds := body
	if pc, ok := body["passwordCredentials"].(map[string]any); ok {
		creds = pc
	}
	username, _ := creds["username"].(string)
	password, _ := creds["password"].(string)
	if username != "steven" || password != "secret" {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid credentials"})
		return
	}
	f.mu.Lock()
	f.signins++
	tok := fmt.Sprintf("session-%d", f.signins)
	f.tokens[tok] = "users/1"
	f.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"user":        map[string]any{"name": "users/1", "username": "steven", "role": "USER"},
		"accessToken": tok,
	})
}

func (f *fakeMemosForWeb) handleMe(w http.ResponseWriter, r *http.Request) {
	tok := bearerFrom(r)
	f.mu.Lock()
	res, ok := f.tokens[tok]
	f.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{
		"name": res, "username": "steven", "role": "USER",
	}})
}

func (f *fakeMemosForWeb) handleUsers(w http.ResponseWriter, r *http.Request) {
	// /api/users/{id}/personalAccessTokens[/{patId}]
	rest := strings.TrimPrefix(r.URL.Path, "/api/users/")
	seg := strings.Split(rest, "/")
	if len(seg) < 2 || seg[1] != "personalAccessTokens" {
		http.NotFound(w, r)
		return
	}
	userResource := "users/" + seg[0]
	tok := bearerFrom(r)
	f.mu.Lock()
	_, ok := f.tokens[tok]
	if !ok {
		f.mu.Unlock()
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch r.Method {
	case http.MethodPost:
		f.patSeq++
		patToken := fmt.Sprintf("memos_pat_%d", f.patSeq)
		f.tokens[patToken] = userResource
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"personalAccessToken": map[string]any{
				"name": fmt.Sprintf("%s/personalAccessTokens/%d", userResource, f.patSeq),
			},
			"token": patToken,
		})
	case http.MethodDelete:
		if len(seg) >= 3 {
			// Best-effort: remove PATs whose numeric suffix matches.
			suffix := "_" + seg[2]
			for t := range f.tokens {
				if strings.HasSuffix(t, suffix) {
					delete(f.tokens, t)
				}
			}
		}
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	default:
		f.mu.Unlock()
		http.Error(w, "method", 405)
	}
}

func (f *fakeMemosForWeb) handleSpaces(w http.ResponseWriter, r *http.Request) {
	tok := bearerFrom(r)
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
		f.mu.Lock()
		f.spaceSeq++
		name := fmt.Sprintf("spaces/%d", f.spaceSeq)
		sp := &memos.Space{Name: name, Title: body["title"], Description: body["description"]}
		f.spaces[name] = sp
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(sp)
	default:
		http.Error(w, "method", 405)
	}
}

func (f *fakeMemosForWeb) handleSpace(w http.ResponseWriter, r *http.Request) {
	tok := bearerFrom(r)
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

func bearerFrom(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	return ""
}
