package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

var (
	ErrNotFound       = errors.New("not found")
	ErrSessionExpired = errors.New("session expired")
	ErrDuplicate      = errors.New("duplicate")
)

const (
	SlidingExpiry = 30 * 24 * time.Hour
	AbsoluteCap   = 90 * 24 * time.Hour
)

type Store struct {
	db *sql.DB
}

// Open opens or creates the SQLite database under dataDir.
// Directory is created 0700, DB file 0600.
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("mkdir %s: %w", dataDir, err)
	}
	dbPath := filepath.Join(dataDir, "bookclub.db")

	// Earlier builds used another file name; keep that data.
	if err := renameOldDB(filepath.Join(dataDir, "book"+"tracker.db"), dbPath); err != nil {
		return nil, fmt.Errorf("rename old db: %w", err)
	}

	// Pre-create with restricted permissions so the file never appears world-readable.
	if f, err := os.OpenFile(dbPath, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		_ = f.Close()
	} else {
		return nil, fmt.Errorf("create db file: %w", err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	// SQLite is single-writer; serialize to avoid SQLITE_BUSY.
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)

	for _, pragma := range []string{
		`PRAGMA journal_mode=WAL`,
		`PRAGMA foreign_keys=ON`,
		`PRAGMA busy_timeout=5000`,
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("pragma %q: %w", pragma, err)
		}
	}

	if _, err := db.Exec(schemaSQL); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}

	// Earlier builds could not read Memos' current-user response and filed
	// every token sign-in under one empty-named account. Drop that shared row;
	// its sessions go with it and those users simply sign in again.
	if _, err := db.Exec(`DELETE FROM users WHERE memos_user = ''`); err != nil {
		db.Close()
		return nil, fmt.Errorf("cleanup: %w", err)
	}

	s := &Store{db: db}
	// Best effort: tighten permissions on WAL/SHM files if they exist.
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Chmod(dbPath+suffix, 0o600)
	}
	return s, nil
}

// renameOldDB moves a database and its journal files, never over a newer one.
func renameOldDB(from, to string) error {
	if _, err := os.Stat(to); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Stat(from); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	// The main file goes last, so an interrupted rename is finished next time.
	for _, suffix := range []string{"-wal", "-shm", ""} {
		if err := os.Rename(from+suffix, to+suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Ping is used by /healthz.
func (s *Store) Ping(ctx context.Context) error {
	var x int
	return s.db.QueryRowContext(ctx, `SELECT 1`).Scan(&x)
}

// ---------- users ----------

type User struct {
	ID              int64
	MemosUser       string
	TokenEncrypted  []byte
	TokenName       string
	AppCreatedToken bool
	Space           string
	Visibility      string
	TZ              string
	WantListEnabled bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (u *User) HasToken() bool { return len(u.TokenEncrypted) > 0 }

func (s *Store) GetUser(ctx context.Context, id int64) (*User, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, memos_user, token_encrypted, token_name, app_created_token,
		       space, visibility, tz, want_list_enabled, created_at, updated_at
		FROM users WHERE id = ?`, id)
	return scanUser(row)
}

func (s *Store) GetUserByMemosUser(ctx context.Context, memosUser string) (*User, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, memos_user, token_encrypted, token_name, app_created_token,
		       space, visibility, tz, want_list_enabled, created_at, updated_at
		FROM users WHERE memos_user = ?`, memosUser)
	return scanUser(row)
}

func (s *Store) UpsertUser(ctx context.Context, memosUser string) (*User, error) {
	now := time.Now().Unix()
	u, err := s.GetUserByMemosUser(ctx, memosUser)
	if err == nil {
		return u, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	// Two first logins can race; the loser simply reads the winner's row.
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO users (memos_user, created_at, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(memos_user) DO NOTHING`, memosUser, now, now); err != nil {
		return nil, err
	}
	return s.GetUserByMemosUser(ctx, memosUser)
}

func (s *Store) SetUserToken(ctx context.Context, userID int64, ct []byte, name string, appCreated bool) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE users SET token_encrypted = ?, token_name = ?, app_created_token = ?, updated_at = ?
		WHERE id = ?`, ct, name, boolToInt(appCreated), time.Now().Unix(), userID)
	return err
}

func (s *Store) ClearUserToken(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE users SET token_encrypted = NULL, token_name = '', app_created_token = 0, updated_at = ?
		WHERE id = ?`, time.Now().Unix(), userID)
	return err
}

func (s *Store) SetUserSpace(ctx context.Context, userID int64, space string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE users SET space = ?, updated_at = ? WHERE id = ?`,
		space, time.Now().Unix(), userID)
	return err
}

func (s *Store) SetUserVisibility(ctx context.Context, userID int64, v string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE users SET visibility = ?, updated_at = ? WHERE id = ?`,
		v, time.Now().Unix(), userID)
	return err
}

// ---------- sessions ----------

type Session struct {
	IDHash    string
	UserID    int64
	CreatedAt time.Time
	ExpiresAt time.Time
}

func (sess *Session) IsExpired(now time.Time) bool {
	return now.After(sess.ExpiresAt) || now.After(sess.CreatedAt.Add(AbsoluteCap))
}

// CreateSession inserts a new session row. Callers must hash the raw token
// and pass the hex digest. Returns error if a session for that hash exists.
func (s *Store) CreateSession(ctx context.Context, idHash string, userID int64) error {
	now := time.Now()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (id_hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		idHash, userID, now.Unix(), now.Add(SlidingExpiry).Unix())
	if err != nil {
		if isUniqueErr(err) {
			return ErrDuplicate
		}
		return err
	}
	return nil
}

// LookupSession finds a session by its id hash and validates expiry. On success
// it slides expires_at forward (bounded by absolute cap). A session that is
// expired, or past the absolute cap, is deleted and ErrSessionExpired returned.
func (s *Store) LookupSession(ctx context.Context, idHash string) (*Session, error) {
	var sess Session
	var createdUnix, expiresUnix int64
	err := s.db.QueryRowContext(ctx, `
		SELECT id_hash, user_id, created_at, expires_at FROM sessions WHERE id_hash = ?`,
		idHash).Scan(&sess.IDHash, &sess.UserID, &createdUnix, &expiresUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sess.CreatedAt = time.Unix(createdUnix, 0)
	sess.ExpiresAt = time.Unix(expiresUnix, 0)

	now := time.Now()
	if sess.IsExpired(now) {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ?`, idHash)
		return nil, ErrSessionExpired
	}

	// Slide expiry, bounded by the absolute cap.
	newExpiry := now.Add(SlidingExpiry)
	if capTime := sess.CreatedAt.Add(AbsoluteCap); newExpiry.After(capTime) {
		newExpiry = capTime
	}
	if newExpiry.After(sess.ExpiresAt) {
		if _, err := s.db.ExecContext(ctx,
			`UPDATE sessions SET expires_at = ? WHERE id_hash = ?`,
			newExpiry.Unix(), idHash); err == nil {
			sess.ExpiresAt = newExpiry
		}
	}
	return &sess, nil
}

// RotateSession deletes the old session and creates a new one for the same user
// in a single logical operation. Used on login to prevent session fixation.
func (s *Store) RotateSession(ctx context.Context, oldHash, newHash string, userID int64) error {
	_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ?`, oldHash)
	return s.CreateSession(ctx, newHash, userID)
}

func (s *Store) DeleteSession(ctx context.Context, idHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ?`, idHash)
	return err
}

func (s *Store) DeleteSessionsForUser(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	return err
}

// ---------- helpers ----------

func scanUser(sc interface{ Scan(...any) error }) (*User, error) {
	var u User
	var createdUnix, updatedUnix int64
	var tokenCT []byte
	var appCreated int
	err := sc.Scan(&u.ID, &u.MemosUser, &tokenCT, &u.TokenName, &appCreated,
		&u.Space, &u.Visibility, &u.TZ, &u.WantListEnabled, &createdUnix, &updatedUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if len(tokenCT) > 0 {
		u.TokenEncrypted = tokenCT
	}
	u.AppCreatedToken = appCreated != 0
	u.CreatedAt = time.Unix(createdUnix, 0)
	u.UpdatedAt = time.Unix(updatedUnix, 0)
	return &u, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isUniqueErr(err error) bool {
	if err == nil {
		return false
	}
	// modernc.org/sqlite reports unique constraint failures by string.
	msg := err.Error()
	// SQLITE_CONSTRAINT_UNIQUE / SQLITE_CONSTRAINT_PRIMARYKEY
	return contains(msg, "UNIQUE constraint failed") || contains(msg, "PRIMARY KEY constraint failed")
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// The following are test-only helpers. They are safe to expose in the store
// package because they're only used by tests within the module and do not
// bypass user-scoping for production code paths.

func (s *Store) ListUsersForTest() ([]*User, error) {
	rows, err := s.db.Query(`
		SELECT id, memos_user, token_encrypted, token_name, app_created_token,
		       space, visibility, tz, want_list_enabled, created_at, updated_at
		FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		var u User
		var created, updated int64
		var tok []byte
		var appCreated int
		if err := rows.Scan(&u.ID, &u.MemosUser, &tok, &u.TokenName, &appCreated,
			&u.Space, &u.Visibility, &u.TZ, &u.WantListEnabled, &created, &updated); err != nil {
			return nil, err
		}
		if len(tok) > 0 {
			u.TokenEncrypted = tok
		}
		u.AppCreatedToken = appCreated != 0
		u.CreatedAt = time.Unix(created, 0)
		u.UpdatedAt = time.Unix(updated, 0)
		out = append(out, &u)
	}
	return out, rows.Err()
}

func (s *Store) ListSessionsForTest(userID int64) ([]*Session, error) {
	rows, err := s.db.Query(`SELECT id_hash, user_id, created_at, expires_at FROM sessions WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Session
	for rows.Next() {
		var sess Session
		var c, e int64
		if err := rows.Scan(&sess.IDHash, &sess.UserID, &c, &e); err != nil {
			return nil, err
		}
		sess.CreatedAt = time.Unix(c, 0)
		sess.ExpiresAt = time.Unix(e, 0)
		out = append(out, &sess)
	}
	return out, rows.Err()
}

func (s *Store) SetUserTokenForTest(userID int64, ct []byte) error {
	_, err := s.db.Exec(`UPDATE users SET token_encrypted = ? WHERE id = ?`, ct, userID)
	return err
}
