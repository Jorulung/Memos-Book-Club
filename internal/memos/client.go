package memos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// Client talks to one Memos server; per-user bearer tokens are passed per call.
type Client struct {
	baseURL string
	http    *http.Client
	auth    *http.Client // sign-in only: never follows redirects
}

type ErrStatus struct {
	Code int
	Body string
}

func (e *ErrStatus) Error() string {
	return fmt.Sprintf("memos returned status %d", e.Code)
}

var (
	ErrNotAllowlisted = errors.New("redirect to non-allowlisted host")
	ErrUnauthorized   = errors.New("memos unauthorized")
)

// transport is shared by all clients: the server address comes from the user,
// so clients are built per call and must not each hold a connection pool.
var transport = &http.Transport{
	Proxy:               http.ProxyFromEnvironment,
	DialContext:         (&net.Dialer{Timeout: 5 * time.Second, Control: refuseLinkLocal}).DialContext,
	ForceAttemptHTTP2:   true,
	MaxIdleConns:        20,
	IdleConnTimeout:     30 * time.Second,
	TLSHandshakeTimeout: 5 * time.Second,
}

// refuseLinkLocal blocks addresses such as cloud metadata services.
func refuseLinkLocal(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if a := ap.Addr().Unmap(); a.IsLinkLocalUnicast() || a.IsUnspecified() || a.IsMulticast() {
		return errors.New("address not allowed")
	}
	return nil
}

func NewClient(baseURL string, _ []string) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("invalid scheme: %s", u.Scheme)
	}

	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http: &http.Client{
			Timeout:       10 * time.Second,
			Transport:     transport,
			CheckRedirect: sameOriginRedirect(u),
		},
		auth: &http.Client{
			Timeout:   10 * time.Second,
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// sameOriginRedirect also compares the scheme, so a token is never replayed
// over plain HTTP after an https MEMOS_URL.
func sameOriginRedirect(want *url.URL) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if req.URL.Scheme != want.Scheme || !strings.EqualFold(req.URL.Host, want.Host) {
			return ErrNotAllowlisted
		}
		return nil
	}
}

// ---------- internal helpers ----------

func (c *Client) do(ctx context.Context, method, path, token string, body, out any) error {
	return c.send(ctx, c.http, method, path, token, body, out)
}

func (c *Client) send(ctx context.Context, hc *http.Client, method, path, token string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// Cap body at 5 MB per spec.
	lr := io.LimitReader(resp.Body, 5<<20)
	respBody, _ := io.ReadAll(lr)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusUnauthorized {
			return ErrUnauthorized
		}
		return &ErrStatus{Code: resp.StatusCode, Body: string(respBody)}
	}
	if out != nil && len(respBody) > 0 {
		return json.Unmarshal(respBody, out)
	}
	return nil
}

// ---------- types ----------
// Shapes follow proto/api in Memos 26.11.3 (REST gateway JSON).

type User struct {
	Name     string `json:"name"` // users/{username}
	Username string `json:"username"`
	Role     string `json:"role"`
}

type PersonalAccessToken struct {
	Name  string // users/{username}/personalAccessTokens/{id}
	Token string // returned only on creation
}

type Space struct {
	Name            string `json:"name"`
	Title           string `json:"title"`
	Description     string `json:"description,omitempty"`
	CurrentUserRole string `json:"currentUserRole,omitempty"` // ADMIN or USER
}

type SpaceMember struct {
	Name string `json:"name"`
	User string `json:"user"` // users/{username}
	Role string `json:"role"`
}

// ---------- auth ----------

// SignIn validates a username and password and returns the short-lived access
// token. Use it to create a PAT, then discard it. Rejected credentials are
// reported as ErrUnauthorized (Memos answers 400 for a wrong password).
func (c *Client) SignIn(ctx context.Context, username, password string) (*User, string, error) {
	body := map[string]any{
		"passwordCredentials": map[string]string{
			"username": username,
			"password": password,
		},
	}
	var resp struct {
		User        *User  `json:"user"`
		AccessToken string `json:"accessToken"`
	}
	if err := c.send(ctx, c.auth, http.MethodPost, "/api/auth/signin", "", body, &resp); err != nil {
		var es *ErrStatus
		if errors.As(err, &es) && (es.Code == http.StatusBadRequest || es.Code == http.StatusForbidden) {
			return nil, "", ErrUnauthorized
		}
		return nil, "", err
	}
	if resp.User == nil || resp.User.Name == "" || resp.AccessToken == "" {
		return nil, "", errors.New("unexpected sign-in response from Memos")
	}
	return resp.User, resp.AccessToken, nil
}

// Me returns the current user for a bearer token. Used to validate PATs.
func (c *Client) Me(ctx context.Context, token string) (*User, error) {
	var resp struct {
		User *User `json:"user"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/auth/me", token, nil, &resp); err != nil {
		return nil, err
	}
	// Never return an empty identity: local accounts are keyed on it.
	if resp.User == nil || resp.User.Name == "" {
		return nil, errors.New("unexpected current-user response from Memos")
	}
	return resp.User, nil
}

// CreatePAT creates a personal access token for a user resource ("users/x").
func (c *Client) CreatePAT(ctx context.Context, accessToken, userResource, description string) (*PersonalAccessToken, error) {
	var resp struct {
		PersonalAccessToken struct {
			Name string `json:"name"`
		} `json:"personalAccessToken"`
		Token string `json:"token"`
	}
	path := "/api/" + userResource + "/personalAccessTokens"
	body := map[string]string{"description": description}
	if err := c.do(ctx, http.MethodPost, path, accessToken, body, &resp); err != nil {
		return nil, err
	}
	if resp.Token == "" || resp.PersonalAccessToken.Name == "" {
		return nil, errors.New("unexpected token response from Memos")
	}
	return &PersonalAccessToken{Name: resp.PersonalAccessToken.Name, Token: resp.Token}, nil
}

// RevokePAT deletes a personal access token.
func (c *Client) RevokePAT(ctx context.Context, token, patResource string) error {
	return c.do(ctx, http.MethodDelete, "/api/"+patResource, token, nil, nil)
}

// ---------- spaces ----------

const maxPages = 100

func pageQuery(next string) string {
	q := url.Values{"pageSize": {"100"}}
	if next != "" {
		q.Set("pageToken", next)
	}
	return "?" + q.Encode()
}

func (c *Client) ListSpaces(ctx context.Context, token string) ([]Space, error) {
	var all []Space
	next := ""
	for range maxPages {
		var resp struct {
			Spaces        []Space `json:"spaces"`
			NextPageToken string  `json:"nextPageToken"`
		}
		if err := c.do(ctx, http.MethodGet, "/api/spaces"+pageQuery(next), token, nil, &resp); err != nil {
			return nil, err
		}
		all = append(all, resp.Spaces...)
		if next = resp.NextPageToken; next == "" {
			break
		}
	}
	return all, nil
}

func (c *Client) GetSpace(ctx context.Context, token, spaceName string) (*Space, error) {
	var sp Space
	if err := c.do(ctx, http.MethodGet, "/api/"+spaceName, token, nil, &sp); err != nil {
		return nil, err
	}
	return &sp, nil
}

func (c *Client) CreateSpace(ctx context.Context, token, title, description string) (*Space, error) {
	body := map[string]string{"title": title, "description": description}
	var sp Space
	if err := c.do(ctx, http.MethodPost, "/api/spaces", token, body, &sp); err != nil {
		return nil, err
	}
	return &sp, nil
}

func (c *Client) PatchSpace(ctx context.Context, token, spaceName, title, description string) (*Space, error) {
	body := map[string]string{"title": title, "description": description}
	var sp Space
	path := "/api/" + spaceName + "?updateMask=title,description"
	if err := c.do(ctx, http.MethodPatch, path, token, body, &sp); err != nil {
		return nil, err
	}
	return &sp, nil
}

func (c *Client) ListMembers(ctx context.Context, token, spaceName string) ([]SpaceMember, error) {
	var all []SpaceMember
	next := ""
	for range maxPages {
		var resp struct {
			SpaceMembers  []SpaceMember `json:"spaceMembers"`
			NextPageToken string        `json:"nextPageToken"`
		}
		if err := c.do(ctx, http.MethodGet, "/api/"+spaceName+"/members"+pageQuery(next), token, nil, &resp); err != nil {
			return nil, err
		}
		all = append(all, resp.SpaceMembers...)
		if next = resp.NextPageToken; next == "" {
			break
		}
	}
	return all, nil
}
