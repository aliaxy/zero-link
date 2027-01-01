//go:build integration

package testenv

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source"
)

// Start at the actual M0 schema, independently of the current migration head.
// Never accept a developer DSN or step down from an unknown version.
func TestSessionMigration(t *testing.T) {
	const dir = "../../../migrations"
	m0 := fstest.MapFS{}
	files, err := filepath.Glob(dir + "/00000[1-3]_*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		m0[filepath.Base(file)] = &fstest.MapFile{Data: data}
	}
	stores, err := Start(t.Context(), m0)
	if err != nil {
		t.Fatal(err)
	}
	cleanup := func(resource io.Closer) {
		t.Cleanup(func() {
			if err := resource.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	cleanup(stores)
	db, err := sql.Open("mysql", stores.MySQL.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	cleanup(db)

	runSQL(t, db, "INSERT INTO admin_user (id, username, password_hash, status) VALUES (42,'fixture','marker',1)")
	runSQL(t, db, `INSERT INTO short_link (id, code, origin_url, status, created_by)
		VALUES (51,'sample','https://example.org',1,42)`)
	runSQL(t, db, "INSERT INTO link_daily_stat (link_id, stat_date, pv, uv) VALUES (51,'2026-12-01',19,7)")

	run := func(ctx context.Context, m *migrate.Migrate, _ source.Driver) error {
		version, dirty, err := m.Version()
		if err != nil || version != 3 || dirty {
			t.Fatalf("expected clean M0 schema, got %d dirty=%t err=%v", version, dirty, err)
		}
		checkM0Data(t, db)
		for i, step := range []struct {
			direction int
			version   uint
		}{{1, 4}, {-1, 3}, {1, 4}} {
			if err := migrationStep(ctx, m, step.direction, step.version); err != nil {
				return fmt.Errorf("migration step %d to version %d: %w", i+1, step.version, err)
			}
			if step.version == 3 {
				checkM0Data(t, db)
				continue
			}
			checkBusinessData(t, db)
			CheckEmptySessions(t, db)
			checkSessionConstraints(t, db)
		}
		return nil
	}
	if err := stores.withMigrator(t.Context(), os.DirFS(dir), run); err != nil {
		t.Fatal(err)
	}
}

func checkBusinessData(t *testing.T, db *sql.DB) {
	t.Helper()
	requireCount(t, db, 1, `SELECT COUNT(*) FROM admin_user a
			JOIN short_link l ON l.created_by=a.id JOIN link_daily_stat d ON d.link_id=l.id
			WHERE a.id=42 AND a.username='fixture' AND a.password_hash='marker' AND a.status=1
			AND l.id=51 AND l.code='sample' AND l.origin_url='https://example.org' AND l.status=1
			AND d.stat_date='2026-12-01' AND d.pv=19 AND d.uv=7`)
}

func checkM0Data(t *testing.T, db *sql.DB) {
	t.Helper()
	checkBusinessData(t, db)
	requireCount(t, db, 0, `SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema=DATABASE() AND table_name IN ('admin_session','admin_refresh_token')`)
}

// CheckEmptySessions verifies that both fresh installations and upgrades start without credentials.
func CheckEmptySessions(t *testing.T, db *sql.DB) {
	t.Helper()
	requireCount(t, db, 0, "SELECT COUNT(*) FROM admin_session")
	requireCount(t, db, 0, "SELECT COUNT(*) FROM admin_refresh_token")
}

func runSQL(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func requireCount(t *testing.T, db *sql.DB, want int, query string) {
	t.Helper()
	var got int
	if err := db.QueryRowContext(t.Context(), query).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("expected %d rows, got %d for %s", want, got, query)
	}
}

func expectMySQLError(t *testing.T, db *sql.DB, code uint16, query string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), query, args...)
	if e, ok := errors.AsType[*mysql.MySQLError](err); !ok || e.Number != code {
		t.Fatalf("expected MySQL error %d, got %v", code, err)
	}
}

func checkSessionConstraints(t *testing.T, db *sql.DB) {
	t.Helper()
	const session = `INSERT INTO admin_session
		(session_id,owner_id,created_at,last_activity_at,idle_expires_at,absolute_expires_at)
		VALUES (?,?,'2026-12-01 00:00:00.123456','2026-12-01 00:00:00.123456',
		'2026-12-01 00:30:00.123456','2026-12-01 08:00:00.123456')`
	const issue = `INSERT INTO admin_refresh_token (digest,session_id,issued_at)
		VALUES (?,?,'2026-12-01 00:00:00.123456')`
	const consume = "UPDATE admin_refresh_token SET consumed_at='2026-12-01 00:01:00' WHERE digest=?"
	first, other := [16]byte{1}, [16]byte{2}
	initialDigest, secondDigest, thirdDigest := [32]byte{1}, [32]byte{2}, [32]byte{3}
	const (
		duplicateKey   = 1062
		parentInUse    = 1451
		missingParent  = 1452
		checkViolation = 3819
	)
	runSQL(t, db, session, first[:], 42)
	runSQL(t, db, session, other[:], 42)
	expectMySQLError(t, db, duplicateKey, session, first[:], 42)
	expectMySQLError(t, db, missingParent, session, make([]byte, 16), 999)
	expectMySQLError(t, db, checkViolation, session, first[:15], 42)
	expectMySQLError(t, db, checkViolation, "UPDATE admin_session SET idle_expires_at=last_activity_at")
	requireCount(t, db, 2, "SELECT COUNT(*) FROM admin_session WHERE cleanup_at='2026-12-01 00:30:00.123456'")
	runSQL(t, db, issue, initialDigest[:], first[:])
	expectMySQLError(t, db, checkViolation, issue, secondDigest[:31], other[:])
	expectMySQLError(t, db, missingParent, issue, secondDigest[:], make([]byte, 16))
	expectMySQLError(t, db, parentInUse, "DELETE FROM admin_session WHERE session_id=?", first[:])
	expectMySQLError(t, db, duplicateKey, issue, secondDigest[:], first[:])
	expectMySQLError(t, db, checkViolation, "UPDATE admin_refresh_token SET consumed_at='2026-11-30'")
	runSQL(t, db, consume, initialDigest[:])
	expectMySQLError(t, db, duplicateKey, issue, initialDigest[:], other[:])
	runSQL(t, db, issue, secondDigest[:], first[:])
	runSQL(t, db, consume, secondDigest[:])
	runSQL(t, db, issue, thirdDigest[:], first[:])
	runSQL(t, db, issue, make([]byte, 32), other[:])
	requireCount(t, db, 2, "SELECT COUNT(*) FROM admin_refresh_token WHERE current_slot IS NULL")
	requireCount(t, db, 2, "SELECT COUNT(*) FROM admin_refresh_token WHERE current_slot=1")
	runSQL(t, db, "UPDATE admin_session SET revoked_at='2026-12-01 00:02:00' WHERE session_id=?", first[:])
	runSQL(t, db, "UPDATE admin_session SET idle_expires_at='2026-12-01 09:00:00' WHERE session_id=?", other[:])
	requireCount(t, db, 1, "SELECT COUNT(*) FROM admin_session WHERE cleanup_at=revoked_at")
	requireCount(t, db, 1, "SELECT COUNT(*) FROM admin_session WHERE cleanup_at=absolute_expires_at")
	checkSessionPlans(t, db)
}

func checkSessionPlans(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, plan := range []struct{ name, key, query string }{
		{"session", "PRIMARY", "SELECT * FROM admin_session WHERE session_id=UNHEX(RPAD('01',32,'0'))"},
		{"digest", "PRIMARY", "SELECT * FROM admin_refresh_token WHERE digest=UNHEX(RPAD('01',64,'0'))"},
		{"owner", "idx_session_owner", "SELECT session_id FROM admin_session WHERE owner_id=42 AND revoked_at IS NULL"},
		{"current", "uk_refresh_current", `SELECT digest FROM admin_refresh_token
			WHERE session_id=UNHEX(RPAD('01',32,'0')) AND current_slot=1`},
		{"cleanup", "idx_session_cleanup", `SELECT session_id FROM admin_session
			WHERE cleanup_at <= '2026-12-01 00:05:00' ORDER BY cleanup_at, session_id LIMIT 100`},
	} {
		// Inspect the selected key, not just the list of candidate indexes.
		var key sql.NullString
		var discard any
		row := db.QueryRowContext(t.Context(), "EXPLAIN FORMAT=TRADITIONAL "+plan.query)
		if err := row.Scan(&discard, &discard, &discard, &discard, &discard, &discard, &key,
			&discard, &discard, &discard, &discard, &discard); err != nil {
			t.Fatal(err)
		}
		t.Logf("plan=%s key=%s", plan.name, key.String)
		if key.String != plan.key {
			t.Errorf("%s expected index %s, got %q", plan.name, plan.key, key.String)
		}
	}
}
