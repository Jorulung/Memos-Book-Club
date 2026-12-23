package config

import (
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	base := map[string]string{"MEMOS_URL": "http://memos:5230/", "SECRET_KEY": strings.Repeat("k", 32)}
	load := func(k, v string) (*Config, error) {
		return Load(func(name string) string {
			if name == k {
				return v
			}
			return base[name]
		})
	}

	c, err := load("", "")
	if err != nil {
		t.Fatal(err)
	}
	if c.MemosURL != "http://memos:5230" || c.MemosPublicURL != c.MemosURL || !c.CookieAuto || c.ListenPort() != "8080" {
		t.Errorf("defaults = %+v", c)
	}

	for _, bad := range [][2]string{
		{"ALLOWED_MEMOS_URLS", "ftp://memos"},
		{"MEMOS_URL", "javascript:alert(1)"},
		{"MEMOS_URL", "http://user:pw@memos"},
		{"MEMOS_PUBLIC_URL", "data:text/html,x"},
		{"SECRET_KEY", "short"},
		{"COOKIE_SECURE", "maybe"},
		{"TRUSTED_PROXY_CIDRS", "10.0.0.0/99"},
	} {
		if _, err := load(bad[0], bad[1]); err == nil {
			t.Errorf("%s=%q: expected an error", bad[0], bad[1])
		}
	}
}
