package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// Upgrading an existing database must keep accounts, sessions and books.
func TestUpgradeKeepsData(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "bookclub.db"))
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(schemaSQL, "    server TEXT NOT NULL DEFAULT '',\n", "", 1)
	old = strings.Replace(old, "UNIQUE(server, memos_user)", "UNIQUE(memos_user)", 1)
	for _, q := range []string{old,
		`INSERT INTO users (memos_user, created_at, updated_at) VALUES ('users/a', 1, 1)`,
		`INSERT INTO sessions (id_hash, user_id, created_at, expires_at) VALUES ('h', 1, 1, 2)`,
		`INSERT INTO books (user_id, title, added_at) VALUES (1, 'Kept', 1)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	for range 2 { // the second start must change nothing
		st, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.AssignServer(t.Context(), "http://memos"); err != nil {
			t.Fatal(err)
		}
		u, err := st.GetUserByMemosUser(t.Context(), "http://memos", "users/a")
		if err != nil || u.ID != 1 {
			t.Fatalf("user: %v", err)
		}
		for _, table := range []string{"books", "sessions"} {
			var n int
			if err := st.db.QueryRow("SELECT COUNT(*) FROM " + table + " WHERE user_id = 1").Scan(&n); err != nil || n != 1 {
				t.Fatalf("%s: n=%d err=%v", table, n, err)
			}
		}
		// Deleting a user still cascades after the rebuild.
		var fk int
		if err := st.db.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
			t.Fatal("foreign keys are off")
		}
		st.Close()
	}
}
