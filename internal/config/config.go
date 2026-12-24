// Package config reads and validates the environment (AGENTS.md §5).
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
)

// Config is the validated server configuration.
type Config struct {
	MemosURL          string
	MemosPublicURL    string
	AllowedMemosURLs  []string // empty: any server
	SecretKey         string
	DataDir           string
	CookieSecure      bool
	CookieAuto        bool // decide per request from how it arrived
	TrustedProxyCIDRs []string
	GoogleBooksKey    string
	Port              string
}

// ListenPort returns the port the HTTP server listens on.
func (c *Config) ListenPort() string {
	if c.Port == "" {
		return "8080"
	}
	return c.Port
}

// Load builds a Config from getenv. Errors never include secret values.
func Load(getenv func(string) string) (*Config, error) {
	c := &Config{
		MemosURL:       strings.TrimRight(strings.TrimSpace(getenv("MEMOS_URL")), "/"),
		MemosPublicURL: strings.TrimRight(strings.TrimSpace(getenv("MEMOS_PUBLIC_URL")), "/"),
		SecretKey:      getenv("SECRET_KEY"),
		DataDir:        strings.TrimSpace(getenv("DATA_DIR")),
		GoogleBooksKey: getenv("GOOGLE_BOOKS_KEY"),
		Port:           strings.TrimSpace(getenv("LISTEN_PORT")),
	}

	if c.MemosURL != "" {
		u, err := NormalizeServerURL(c.MemosURL)
		if err != nil {
			return nil, fmt.Errorf("MEMOS_URL: %w", err)
		}
		c.MemosURL = u
	}
	if c.MemosPublicURL == "" {
		c.MemosPublicURL = c.MemosURL
	} else if err := checkURL("MEMOS_PUBLIC_URL", c.MemosPublicURL); err != nil {
		return nil, err
	}
	for _, item := range strings.Split(getenv("ALLOWED_MEMOS_URLS"), ",") {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		u, err := NormalizeServerURL(item)
		if err != nil {
			return nil, fmt.Errorf("ALLOWED_MEMOS_URLS: %w", err)
		}
		c.AllowedMemosURLs = append(c.AllowedMemosURLs, u)
	}
	if c.SecretKey != "" && len(c.SecretKey) < 32 { // empty: see LoadSecret
		return nil, errors.New("SECRET_KEY must be at least 32 bytes")
	}
	if c.DataDir == "" {
		c.DataDir = "/app/data"
	}
	if v := strings.TrimSpace(getenv("COOKIE_SECURE")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, errors.New("COOKIE_SECURE must be true or false")
		}
		c.CookieSecure = b
	} else {
		c.CookieAuto = true
	}
	for _, item := range strings.Split(getenv("TRUSTED_PROXY_CIDRS"), ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, err := ParseProxy(item); err != nil {
			return nil, fmt.Errorf("TRUSTED_PROXY_CIDRS: invalid entry %q", item)
		}
		c.TrustedProxyCIDRs = append(c.TrustedProxyCIDRs, item)
	}
	return c, nil
}

// ParseProxy accepts a CIDR or a single IP address.
func ParseProxy(s string) (netip.Prefix, error) {
	if p, err := netip.ParsePrefix(s); err == nil {
		return p, nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(a, a.BitLen()), nil
}

func checkURL(name, raw string) error {
	u, err := url.Parse(raw)
	// The value is not echoed: it may contain credentials.
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return fmt.Errorf("%s must be an http(s) URL without credentials", name)
	}
	return nil
}

// ServerAllowed reports whether users may connect to a normalized address.
// MEMOS_URL is always allowed.
func (c *Config) ServerAllowed(u string) bool {
	return u != "" && (len(c.AllowedMemosURLs) == 0 || u == c.MemosURL || slices.Contains(c.AllowedMemosURLs, u))
}

// NormalizeServerURL gives one spelling per Memos server, since accounts are
// keyed on it. An address without a scheme is taken as https.
func NormalizeServerURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(raw) > 300 {
		return "", errors.New("must be an http or https address")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if p := u.Port(); p != "" && !(u.Scheme == "http" && p == "80") && !(u.Scheme == "https" && p == "443") {
		host += ":" + p
	}
	p := strings.TrimRight(path.Clean("/"+u.EscapedPath()), "/")
	return u.Scheme + "://" + host + p, nil
}
