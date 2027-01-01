//go:build bench

package benchmark

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const (
	linkCount   = 10_000
	seedVersion = "v1"
	hotCode     = "b100000"
	destination = "https://example.org/benchmark/0"
)

func seed(ctx context.Context, db *sql.DB) error {
	var owner int64
	const ownerQuery = "SELECT id FROM admin_user WHERE status=1 ORDER BY id LIMIT 1"
	if err := db.QueryRowContext(ctx, ownerQuery).Scan(&owner); err != nil {
		return err
	}
	const batch = 500
	const insert = "INSERT INTO short_link(code,origin_url,status,created_by) VALUES "
	query := insert + strings.TrimSuffix(strings.Repeat("(?,?,1,?),", batch), ",")
	for base := 0; base < linkCount; base += batch {
		args := make([]any, 0, 3*batch)
		for n := base; n < base+batch; n++ {
			args = append(args, fmt.Sprintf("b1%05d", n), fmt.Sprintf("https://example.org/benchmark/%d", n), owner)
		}
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	var rows, unique, active, hot int
	const verify = `SELECT COUNT(*), COUNT(DISTINCT code),
	SUM(status=1 AND expire_at IS NULL AND deleted_at IS NULL),
	SUM(BINARY code=? AND BINARY origin_url=?) FROM short_link`
	if err := db.QueryRowContext(ctx, verify, hotCode, destination).Scan(&rows, &unique, &active, &hot); err != nil {
		return err
	}
	if rows != linkCount || unique != linkCount || active != linkCount || hot != 1 {
		return errors.New("benchmark link verification failed")
	}
	return nil
}
