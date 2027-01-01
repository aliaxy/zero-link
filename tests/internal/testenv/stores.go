//go:build integration || bench

// Package testenv owns disposable, local stores for integration tests and benchmarks.
package testenv

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	migratemysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/redis/go-redis/v9"
)

// RunLabel identifies containers owned by a single test or benchmark run.
const RunLabel = "zero-link.test.run"

// StartError identifies the run even when initialization could not return Stores.
type StartError struct {
	RunID string
	Err   error
}

func (e *StartError) Error() string { return fmt.Sprintf("test stores %s: %v", e.RunID, e.Err) }
func (e *StartError) Unwrap() error { return e.Err }

// Stores provides connection settings for one suite. Never log the credentials.
type Stores struct {
	RunID                      string
	MySQL                      *mysql.Config
	Redis                      redis.Options
	MySQLImageID, RedisImageID string
	Docker                     DockerInfo
	MySQLVersion, RedisVersion string

	worker    *storeWorker
	debugHold time.Duration
}

// Start applies migrations from the supplied directory to a new, private database.
// Call Close after all clients and services have stopped.
func Start(ctx context.Context, migrations fs.FS) (_ *Stores, err error) {
	s := &Stores{RunID: rand.Text(), MySQL: mysql.NewConfig()}
	if value := os.Getenv("ZERO_LINK_TEST_DEBUG_HOLD"); value != "" && os.Getenv("CI") == "" {
		s.debugHold, err = time.ParseDuration(value)
		if err != nil || s.debugHold < 0 || s.debugHold > 5*time.Minute {
			return nil, errors.New("ZERO_LINK_TEST_DEBUG_HOLD must be a duration from 0s to 5m")
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	defer func() {
		if err != nil {
			err = &StartError{RunID: s.RunID, Err: errors.Join(err, s.Close())}
		}
	}()

	if err := checkDocker(ctx, nil); err != nil {
		return nil, err
	}
	cfg := s.MySQL
	cfg.User, cfg.DBName = storeUser, storeDatabase
	cfg.Net, cfg.ParseTime = "tcp", true
	cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout = 5*time.Second, 15*time.Second, 15*time.Second
	if err := s.startWorker(ctx); err != nil {
		return nil, err
	}
	if err := s.initialize(ctx, migrations); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Stores) initialize(ctx context.Context, migrations fs.FS) (err error) {
	cache := redis.NewClient(&s.Redis)
	defer func() { err = errors.Join(err, cache.Close()) }()
	info, err := cache.Info(ctx, "server").Result()
	if err != nil {
		return fmt.Errorf("connect to Redis: %w", err)
	}
	for line := range strings.Lines(info) {
		if version, found := strings.CutPrefix(line, "redis_version:"); found {
			s.RedisVersion = strings.TrimSpace(version)
		}
	}

	db, err := sql.Open("mysql", s.MySQL.FormatDSN())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if err := db.QueryRowContext(ctx, "SELECT VERSION()").Scan(&s.MySQLVersion); err != nil {
		return fmt.Errorf("connect to MySQL: %w", err)
	}
	if err := s.withMigrator(ctx, migrations, migrateAll); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	var admin int
	const seed = "SELECT id FROM admin_user WHERE username='admin' AND status=1"
	if err := db.QueryRowContext(ctx, seed).Scan(&admin); err != nil {
		return fmt.Errorf("check seeded administrator: %w", err)
	}
	return ctx.Err()
}

func (s *Stores) withMigrator(ctx context.Context, migrations fs.FS,
	run func(context.Context, *migrate.Migrate, source.Driver) error,
) (err error) {
	src, err := iofs.New(migrations, ".")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, src.Close()) }()

	cfg := s.MySQL.Clone()
	cfg.MultiStatements = true
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	driver, err := migratemysql.WithConnection(ctx, conn, &migratemysql.Config{
		DatabaseName:     cfg.DBName,
		StatementTimeout: cfg.ReadTimeout,
	})
	if err != nil {
		return errors.Join(err, conn.Close())
	}
	// WithConnection takes ownership of conn on success. The caller still owns db.
	defer func() { err = errors.Join(err, driver.Close()) }()
	m, err := migrate.NewWithInstance("iofs", src, "mysql", driver)
	if err != nil {
		return err
	}

	return run(ctx, m, src)
}

func migrateAll(ctx context.Context, m *migrate.Migrate, src source.Driver) error {
	next, err := src.First()
	for err == nil {
		if err := migrationStep(ctx, m, 1, next); err != nil {
			return err
		}
		next, err = src.Next(next)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
	}
	return err
}

// v4.19.1 races on GracefulStop. Finish at most the current bounded step
// and check cancellation before asking the library to read the next file.
func migrationStep(ctx context.Context, m *migrate.Migrate, direction int, want uint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := m.Steps(direction); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	version, dirty, err := m.Version()
	if err != nil {
		return err
	}
	if dirty || version != want {
		return fmt.Errorf("expected clean migration %d, got version %d (dirty=%t)", want, version, dirty)
	}
	return nil
}

// Close removes this run's containers and anonymous volumes, even after cancellation.
func (s *Stores) Close() error {
	if s.worker == nil {
		return nil
	}
	if s.debugHold > 0 && len(s.worker.ids) > 0 {
		fmt.Fprintf(os.Stderr, "test stores %s: automatic cleanup in %s. To remove now, run docker rm -fv %s\n",
			s.RunID, s.debugHold, strings.Join(s.worker.ids, " "))
		time.Sleep(s.debugHold)
	}
	err := s.worker.close(s.RunID)
	s.worker = nil
	return err
}
