package store

import (
	"context"
	"database/sql"
	"time"

	"memos-book-club/internal/books"
)

const bookCols = `id, isbn, title, authors, COALESCE(year,0), COALESCE(rating,0), owned, status,
	previous_status, started_on, finished_on, notes, memo_id, memo_name, synced_content, sync_state, cover_url`

func scanBook(sc interface{ Scan(...any) error }) (b books.Book, err error) {
	err = sc.Scan(&b.ID, &b.ISBN, &b.Title, &b.Authors, &b.Year, &b.Rating, &b.Owned, &b.Status,
		&b.PreviousStatus, &b.StartedOn, &b.FinishedOn, &b.Notes, &b.MemoID, &b.MemoName, &b.SyncedContent, &b.SyncState, &b.CoverURL)
	return b, err
}

func (s *Store) GetBook(ctx context.Context, userID, id int64) (books.Book, error) {
	return scanBook(s.db.QueryRowContext(ctx, `SELECT `+bookCols+` FROM books WHERE user_id=? AND id=?`, userID, id))
}

func (s *Store) ListBooks(ctx context.Context, userID int64) ([]books.Book, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+bookCols+` FROM books WHERE user_id=? ORDER BY added_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []books.Book
	for rows.Next() {
		b, err := scanBook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) AddBook(ctx context.Context, userID int64, b books.Book) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO books
		(user_id, isbn, title, authors, year, owned, status, memo_id, added_at, cover_url) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		userID, b.ISBN, b.Title, b.Authors, b.Year, boolToInt(b.Owned), b.Status, b.MemoID, time.Now().Unix(), b.CoverURL)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateBook saves every editable field of the user's own book.
func (s *Store) UpdateBook(ctx context.Context, userID int64, b books.Book) error {
	return updateBook(ctx, s.db, userID, b)
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func updateBook(ctx context.Context, db execer, userID int64, b books.Book) error {
	return oneRow(db.ExecContext(ctx, `UPDATE books SET title=?, authors=?, year=NULLIF(?,0), isbn=?, owned=?, status=?,
		previous_status=?, rating=NULLIF(?,0), started_on=?, finished_on=?, notes=?, memo_id=?, memo_name=?,
		synced_content=?, sync_state=? WHERE user_id=? AND id=?`,
		b.Title, b.Authors, b.Year, b.ISBN, boolToInt(b.Owned), b.Status, b.PreviousStatus, b.Rating,
		b.StartedOn, b.FinishedOn, b.Notes, b.MemoID, b.MemoName, b.SyncedContent, b.SyncState, userID, b.ID))
}

// SetCover stores the cover address of the user's own book. UpdateBook leaves it alone.
func (s *Store) SetCover(ctx context.Context, userID, id int64, url string) error {
	return oneRow(s.db.ExecContext(ctx, `UPDATE books SET cover_url=? WHERE user_id=? AND id=?`, url, userID, id))
}

// SaveSync stores a book and replaces its open conflicts.
func (s *Store) SaveSync(ctx context.Context, userID int64, b books.Book, conflicts []books.Conflict) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := updateBook(ctx, tx, userID, b); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM conflicts WHERE user_id=? AND entity='book' AND entity_id=?`, userID, b.ID); err != nil {
		return err
	}
	for _, c := range conflicts {
		if _, err := tx.ExecContext(ctx, `INSERT INTO conflicts (user_id, entity, entity_id, field, local_value, remote_value, detected_at)
			VALUES (?,'book',?,?,?,?,?)`, userID, b.ID, c.Field, c.Local, c.Remote, time.Now().Unix()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ListConflicts(ctx context.Context, userID, bookID int64) ([]books.Conflict, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT field, local_value, remote_value FROM conflicts
		WHERE user_id=? AND entity='book' AND entity_id=? ORDER BY id`, userID, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []books.Conflict
	for rows.Next() {
		var c books.Conflict
		if err := rows.Scan(&c.Field, &c.Local, &c.Remote); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ConnectedUserIDs is for the background sync only.
func (s *Store) ConnectedUserIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM users WHERE length(token_encrypted) > 0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) DeleteBook(ctx context.Context, userID, id int64) error {
	if err := oneRow(s.db.ExecContext(ctx, `DELETE FROM books WHERE user_id=? AND id=?`, userID, id)); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM conflicts WHERE user_id=? AND entity='book' AND entity_id=?`, userID, id)
	return err
}

func oneRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) SetUserTZ(ctx context.Context, userID int64, tz string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET tz=?, updated_at=? WHERE id=?`, tz, time.Now().Unix(), userID)
	return err
}

func (s *Store) IgnoreMemo(ctx context.Context, userID int64, name string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO ignored_memos (user_id, memo_name) VALUES (?,?)`, userID, name)
	return err
}

func (s *Store) IgnoredMemos(ctx context.Context, userID int64) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT memo_name FROM ignored_memos WHERE user_id=?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out[n] = true
	}
	return out, rows.Err()
}
