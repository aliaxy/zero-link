//go:build bench

package testenv

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"time"
)

const (
	benchArg   = "--zero-link-benchmark"
	controlArg = "--zero-link-quota-control"
)

// BenchmarkSupervisor handles the child invocation in the benchmark executable and its tests.
// Seeding is performed in the owner of the disposable stores, before RPC loads its filter.
func BenchmarkSupervisor(quota int, seed func(context.Context, *sql.DB) error,
	load func(context.Context, string, string) (time.Time, error),
) {
	if len(os.Args) != 2 || (os.Args[1] != benchArg && os.Args[1] != controlArg) {
		return
	}
	if os.Args[1] == controlArg {
		quota = 20
	}
	runSupervisor(func(s *serviceStack) error {
		if os.Args[1] == benchArg {
			s.load = load
		}
		return s.startWith(func(ctx context.Context, stores *Stores, f *fixtures) error {
			f.api.RateLimit.RedirectPerIPPerSecond = quota
			f.api.RateLimit.LoginPerIPPerMinute = 10
			db, err := sql.Open("mysql", stores.MySQL.FormatDSN())
			if err != nil {
				return err
			}
			return errors.Join(seed(ctx, db), db.Close())
		})
	})
}

// StartBenchmark starts an isolated stack using the matching benchmark supervisor.
func StartBenchmark(ctx context.Context, root string) (*Stack, error) {
	return startStack(ctx, root, benchArg)
}

// StartQuotaControl starts a separate stack at the documented development quota.
func StartQuotaControl(ctx context.Context, root string) (*Stack, error) {
	return startStack(ctx, root, controlArg)
}

// StartLoad sends the private output directory after the initial observations.
func (s *Stack) StartLoad(dir string) (<-chan LoadResult, error) {
	if err := json.NewEncoder(s.input).Encode(dir); err != nil {
		return nil, err
	}
	return s.loadDone, nil
}
