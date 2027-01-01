package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type dueSession struct {
	owner int64
	id    []byte
}

// Cleanup removes at most 100 due sessions, each in its own bounded transaction.
func (s *SessionStore) Cleanup(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT owner_id,session_id FROM admin_session
 WHERE cleanup_at<=? ORDER BY cleanup_at,session_id LIMIT 100`, s.now())
	if err != nil {
		return fmt.Errorf("list due sessions: %w", err)
	}
	var due []dueSession
	for rows.Next() {
		var item dueSession
		if err := rows.Scan(&item.owner, &item.id); err != nil {
			return fmt.Errorf("scan due session: %w", errors.Join(err, rows.Close()))
		}
		due = append(due, item)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate due sessions: %w", err)
	}
	for _, item := range due {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("purge due session: %w", err)
		}
		if err := s.purge(ctx, item); err != nil {
			return fmt.Errorf("purge due session: %w", err)
		}
	}
	return nil
}

func (s *SessionStore) purge(ctx context.Context, item dueSession) error {
	return s.transact(ctx, func(tx *sql.Tx) error {
		_, err := s.lockOwner(ctx, tx, item.owner)
		if errors.Is(err, ErrSessionDenied) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("lock cleanup owner: %w", err)
		}
		var dueAt sql.NullTime
		err = tx.QueryRowContext(ctx,
			"SELECT cleanup_at FROM admin_session WHERE owner_id=? AND session_id=? FOR UPDATE",
			item.owner, item.id).Scan(&dueAt)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read cleanup deadline: %w", err)
		}
		if !dueAt.Valid || s.now().Before(dueAt.Time) {
			return nil
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM admin_refresh_token WHERE session_id=? LIMIT 500", item.id)
		if err != nil {
			return fmt.Errorf("delete credential batch: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("count deleted credentials: %w", err)
		}
		// Another pass removes the parent after the last full batch.
		if n == 500 {
			return nil
		}
		return expectOne(tx.ExecContext(ctx, "DELETE FROM admin_session WHERE session_id=?", item.id))
	})
}
