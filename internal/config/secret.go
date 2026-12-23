package config

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LoadSecret fills an empty SecretKey from DataDir/secret.key, creating the
// file on first start.
func (c *Config) LoadSecret() error {
	if c.SecretKey != "" {
		return nil
	}
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return err
	}
	name := filepath.Join(c.DataDir, "secret.key")
	b, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		// Write fully, then rename, so a crash leaves no half-written key.
		b = []byte(rand.Text() + rand.Text())
		if err = os.WriteFile(name+".tmp", b, 0o600); err == nil {
			err = os.Rename(name+".tmp", name)
		}
	}
	if err != nil {
		return fmt.Errorf("secret key file: %w", err)
	}
	if c.SecretKey = strings.TrimSpace(string(b)); len(c.SecretKey) < 32 {
		return fmt.Errorf("%s is damaged: it must hold at least 32 characters", name)
	}
	return nil
}
