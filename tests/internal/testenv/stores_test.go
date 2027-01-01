//go:build integration

package testenv_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/aliaxy/zero-link/tests/internal/testenv"
	"github.com/moby/moby/client"
	"github.com/redis/go-redis/v9"
	tc "github.com/testcontainers/testcontainers-go"
)

func TestStoresStartWithRepositorySchema(t *testing.T) {
	for _, key := range []string{"MYSQL_DSN", "ZERO_LINK_MIGRATE_DSN", "REDIS_ADDR"} {
		t.Setenv(key, "invalid-address")
	}

	var firstID string
	withStores(t, func(stores *testenv.Stores, db *sql.DB, cache *redis.Client) {
		firstID = stores.RunID
		const marker = "INSERT INTO reserved_code(code, reserved_at) VALUES ('marker', UTC_TIMESTAMP())"
		if _, err := db.ExecContext(t.Context(), marker); err != nil {
			t.Fatal(err)
		}
		if err := cache.Set(t.Context(), "marker", firstID, 0).Err(); err != nil {
			t.Fatal(err)
		}
	})
	checkContainers(t, firstID, 0)

	withStores(t, func(stores *testenv.Stores, db *sql.DB, cache *redis.Client) {
		if stores.RunID == firstID {
			t.Fatal("second start reused the run ID")
		}
		var count int
		query := "SELECT COUNT(*) FROM reserved_code WHERE code='marker'"
		if err := db.QueryRowContext(t.Context(), query).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatal("second database contains a marker from the first run")
		}
		if err := cache.Get(t.Context(), "marker").Err(); !errors.Is(err, redis.Nil) {
			t.Fatalf("expected an empty second Redis store, got %v", err)
		}
	})
}

func withStores(t *testing.T, visit func(*testenv.Stores, *sql.DB, *redis.Client)) {
	t.Helper()
	stores, err := testenv.Start(t.Context(), os.DirFS("../../../migrations"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeResource(t, stores)
	checkContainers(t, stores.RunID, 2)
	t.Logf("run %s: MySQL %s (%s), Redis %s (%s)", stores.RunID,
		stores.MySQLVersion, stores.MySQLImageID, stores.RedisVersion, stores.RedisImageID)
	if !strings.HasPrefix(stores.MySQLVersion, "8.4.") || !strings.HasPrefix(stores.RedisVersion, "7.4.") ||
		stores.MySQLImageID == "" || stores.RedisImageID == "" || stores.RunID == "" {
		t.Fatal("missing identity or unexpected store version")
	}
	if stores.MySQL.MultiStatements {
		t.Fatal("migration-only settings leaked into the application DSN")
	}
	db, err := sql.Open("mysql", stores.MySQL.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer closeResource(t, db)
	cache := redis.NewClient(&stores.Redis)
	defer closeResource(t, cache)
	checkSeed(t, db)
	visit(stores, db, cache)
}

func checkSeed(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := t.Context()
	var version uint
	var dirty bool
	if err := db.QueryRowContext(ctx, "SELECT version, dirty FROM schema_migrations").Scan(&version, &dirty); err != nil {
		t.Fatal(err)
	}
	if version < 4 || dirty {
		t.Fatalf("unexpected schema: version=%d dirty=%t", version, dirty)
	}
	testenv.CheckEmptySessions(t, db)
	var status int
	if err := db.QueryRowContext(ctx, "SELECT status FROM admin_user WHERE username='admin'").Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != 1 {
		t.Fatal("seeded administrator is inactive")
	}
}

func closeResource(t *testing.T, c io.Closer) {
	t.Helper()
	if err := c.Close(); err != nil {
		t.Error(err)
	}
}

func TestCanceledStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	stores, err := testenv.Start(ctx, os.DirFS("../../../migrations"))
	if stores != nil {
		closeResource(t, stores)
		t.Fatal("canceled start returned stores")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestMigrationFailure(t *testing.T) {
	broken := fstest.MapFS{"000001_broken.up.sql": {Data: []byte("invalid")}}
	stores, err := testenv.Start(t.Context(), broken)
	if stores != nil {
		closeResource(t, stores)
		t.Fatal("failed migration returned live stores")
	}
	var failure *testenv.StartError
	if !errors.As(err, &failure) || !strings.Contains(err.Error(), "apply migrations") {
		t.Fatalf("expected a migration failure, got %v", err)
	}

	// Verify teardown before the reaper can mask a missed cleanup.
	checkContainers(t, failure.RunID, 0)
}

func checkContainers(t *testing.T, runID string, want int) (*tc.DockerClient, []string) {
	t.Helper()
	if runID == "" {
		t.Fatal("missing run ID")
	}
	docker, err := tc.NewDockerClientWithOpts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeResource(t, docker) })
	result, err := docker.ContainerList(t.Context(), client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", testenv.RunLabel+"="+runID),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != want {
		t.Fatalf("run %s has %d containers, want %d", runID, len(result.Items), want)
	}
	var ids []string
	for _, item := range result.Items {
		if item.Labels[testenv.RunLabel] != runID {
			t.Fatal("unexpected container owner")
		}
		ids = append(ids, item.ID)
	}
	return docker, ids
}

func TestCloseAfterManualRemoval(t *testing.T) {
	stores, err := testenv.Start(t.Context(), os.DirFS("../../../migrations"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeResource(t, stores) })
	docker, ids := checkContainers(t, stores.RunID, 2)
	// Simulate manual removal of one owned container using the printed -fv flags.
	_, err = docker.ContainerRemove(t.Context(), ids[0], client.ContainerRemoveOptions{
		Force: true, RemoveVolumes: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	closeResource(t, stores)
	checkContainers(t, stores.RunID, 0)
}

func TestDebugHoldIsBoundedAndLocal(t *testing.T) {
	t.Setenv("ZERO_LINK_TEST_DEBUG_HOLD", "1h")
	t.Setenv("CI", "")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := testenv.Start(ctx, os.DirFS("../../../migrations"))
	if err == nil || !strings.Contains(err.Error(), "ZERO_LINK_TEST_DEBUG_HOLD") {
		t.Fatalf("expected an invalid debug hold error, got %v", err)
	}
	t.Setenv("CI", "true")
	_, err = testenv.Start(ctx, os.DirFS("../../../migrations"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("CI should ignore the local debug setting, got %v", err)
	}
}

// Cancel on the first real migration read, after both stores are running.
type cancelOnRead struct {
	fs.FS
	cancel context.CancelFunc
	reads  atomic.Int32
}

func (f *cancelOnRead) Open(name string) (fs.File, error) {
	if strings.HasSuffix(name, ".up.sql") && f.reads.Add(1) == 1 {
		f.cancel()
	}
	return f.FS.Open(name)
}

func TestCancelDuringMigration(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	files := &cancelOnRead{FS: os.DirFS("../../../migrations"), cancel: cancel}
	stores, err := testenv.Start(ctx, files)
	if stores != nil {
		closeResource(t, stores)
		t.Fatal("expected a canceled start")
	}
	var failure *testenv.StartError
	if !errors.As(err, &failure) || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected migration cancellation, got %v", err)
	}
	checkContainers(t, failure.RunID, 0)
	if n := files.reads.Load(); n != 1 {
		t.Errorf("opened %d up migrations after cancellation, want one in total", n)
	}
}
