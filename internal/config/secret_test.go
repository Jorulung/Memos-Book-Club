package config

import "testing"

func TestLoadSecretIsStable(t *testing.T) {
	dir := t.TempDir()
	a, b := &Config{DataDir: dir}, &Config{DataDir: dir}
	if err := a.LoadSecret(); err != nil {
		t.Fatal(err)
	}
	if err := b.LoadSecret(); err != nil || a.SecretKey != b.SecretKey || len(a.SecretKey) < 32 {
		t.Fatalf("key changed between starts: %v", err)
	}
}
