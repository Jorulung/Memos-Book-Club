package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenKeepsOldDatabase(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertUser(t.Context(), "http://memos", "users/kept"); err != nil {
		t.Fatal(err)
	}
	st.Close()
	old := filepath.Join(dir, "book"+"tracker.db")
	if err := os.Rename(filepath.Join(dir, "bookclub.db"), old); err != nil {
		t.Fatal(err)
	}
	if st, err = Open(dir); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.GetUserByMemosUser(t.Context(), "http://memos", "users/kept"); err != nil {
		t.Fatal("data lost:", err)
	}
}
