package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type ListMemo struct{ MemoID, MemoName, Content, State string }

// GetListMemo returns a zero value if the list has never been created.
func (s *Store) GetListMemo(ctx context.Context, userID int64, name string) (ListMemo, error) {
	var m ListMemo
	err := s.db.QueryRowContext(ctx, `SELECT memo_id, memo_name, synced_content, sync_state FROM list_memos
		WHERE user_id=? AND list_name=?`, userID, name).Scan(&m.MemoID, &m.MemoName, &m.Content, &m.State)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return m, err
}

func (s *Store) SaveListMemo(ctx context.Context, userID int64, name string, m ListMemo) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO list_memos (user_id, list_name, memo_id, memo_name, synced_content, synced_at, sync_state)
		VALUES (?,?,?,?,?,?,?) ON CONFLICT(user_id, list_name) DO UPDATE SET memo_id=excluded.memo_id,
		memo_name=excluded.memo_name, synced_content=excluded.synced_content, synced_at=excluded.synced_at, sync_state=excluded.sync_state`,
		userID, name, m.MemoID, m.MemoName, m.Content, time.Now().Unix(), m.State)
	return err
}

func (s *Store) SetWantListEnabled(ctx context.Context, userID int64, on bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET want_list_enabled=?, updated_at=? WHERE id=?`,
		boolToInt(on), time.Now().Unix(), userID)
	return err
}
