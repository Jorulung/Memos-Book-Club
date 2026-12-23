package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestOpen_Permissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("data dir perm = %o, want 0700", info.Mode().Perm())
	}

	dbInfo, err := os.Stat(filepath.Join(dir, "bookclub.db"))
	if err != nil {
		t.Fatal(err)
	}
	if dbInfo.Mode().Perm() != 0o600 {
		t.Errorf("db perm = %o, want 0600", dbInfo.Mode().Perm())
	}
}

func TestUserCRUD(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	u, err := st.UpsertUser(ctx, "http://memos", "users/1")
	if err != nil {
		t.Fatal(err)
	}
	if u.MemosUser != "users/1" {
		t.Errorf("memos_user = %q", u.MemosUser)
	}
	// Upserting the same memos_user is idempotent.
	u2, err := st.UpsertUser(ctx, "http://memos", "users/1")
	if err != nil {
		t.Fatal(err)
	}
	if u2.ID != u.ID {
		t.Errorf("upsert created new user: %d vs %d", u.ID, u2.ID)
	}

	if err := st.SetUserToken(ctx, u.ID, []byte("ciphertext"), "Memos Book Club", true); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetUser(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(got.TokenEncrypted) != "ciphertext" {
		t.Errorf("token = %q", got.TokenEncrypted)
	}
	if !got.AppCreatedToken {
		t.Errorf("app_created_token = false")
	}

	if err := st.ClearUserToken(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetUser(ctx, u.ID)
	if got.HasToken() {
		t.Errorf("token was not cleared")
	}
}

func TestSessionLifecycle(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	u, err := st.UpsertUser(ctx, "http://memos", "users/1")
	if err != nil {
		t.Fatal(err)
	}
	const hash = "deadbeef"
	if err := st.CreateSession(ctx, hash, u.ID); err != nil {
		t.Fatal(err)
	}
	// Duplicate create is rejected.
	if err := st.CreateSession(ctx, hash, u.ID); !errors.Is(err, ErrDuplicate) {
		t.Errorf("duplicate create: %v", err)
	}
	// Lookup returns the session.
	sess, err := st.LookupSession(ctx, hash)
	if err != nil {
		t.Fatal(err)
	}
	if sess.UserID != u.ID {
		t.Errorf("user_id = %d", sess.UserID)
	}
	// Delete removes it.
	if err := st.DeleteSession(ctx, hash); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LookupSession(ctx, hash); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected not found, got %v", err)
	}
}

func TestSessionExpiry(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	u, _ := st.UpsertUser(ctx, "http://memos", "users/1")
	const hash = "expired"
	if err := st.CreateSession(ctx, hash, u.ID); err != nil {
		t.Fatal(err)
	}
	// Manually set expires_at to the past.
	past := time.Now().Add(-time.Hour).Unix()
	if _, err := st.db.ExecContext(ctx, `UPDATE sessions SET expires_at = ? WHERE id_hash = ?`, past, hash); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LookupSession(ctx, hash); !errors.Is(err, ErrSessionExpired) {
		t.Errorf("expected ErrSessionExpired, got %v", err)
	}
	// Row should have been removed.
	var n int
	_ = st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE id_hash = ?`, hash).Scan(&n)
	if n != 0 {
		t.Errorf("expired session was not deleted: count=%d", n)
	}
}

func TestSessionAbsoluteCap(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	u, _ := st.UpsertUser(ctx, "http://memos", "users/1")
	const hash = "old"
	if err := st.CreateSession(ctx, hash, u.ID); err != nil {
		t.Fatal(err)
	}
	// Pretend the session was created 91 days ago, but its sliding expiry
	// is still in the future. The absolute cap must still reject it.
	created := time.Now().Add(-91 * 24 * time.Hour).Unix()
	future := time.Now().Add(30 * 24 * time.Hour).Unix()
	if _, err := st.db.ExecContext(ctx,
		`UPDATE sessions SET created_at = ?, expires_at = ? WHERE id_hash = ?`,
		created, future, hash); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LookupSession(ctx, hash); !errors.Is(err, ErrSessionExpired) {
		t.Errorf("expected absolute cap to reject, got %v", err)
	}
}

func TestRotateSession(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	u, _ := st.UpsertUser(ctx, "http://memos", "users/1")
	const oldHash, newHash = "old", "new"
	if err := st.CreateSession(ctx, oldHash, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.RotateSession(ctx, oldHash, newHash, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LookupSession(ctx, oldHash); !errors.Is(err, ErrNotFound) {
		t.Errorf("old session still exists: %v", err)
	}
	if _, err := st.LookupSession(ctx, newHash); err != nil {
		t.Errorf("new session missing: %v", err)
	}
}
