//go:build integration

// Package integration_test exercises the HTTP → RPC → MySQL/Redis chain.
// Run make test-e2e with a local Docker daemon. No development stores are used.
package integration_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/aliaxy/zero-link/tests/internal/testenv"
)

const (
	testAdminUsername = "admin"
	testAdminPassword = "zerolink"
)

var (
	apiBase    string
	suiteCtx   context.Context
	fixturesDB *sql.DB
)

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) (code int) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root, err := filepath.Abs("../..")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	stack, err := testenv.StartStack(ctx, root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "integration: setup:", err)
		return 1
	}
	defer func() {
		if err := stack.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "integration: teardown:", err)
			code = 1
		}
	}()
	apiBase = stack.APIURL
	fixturesDB, err = sql.Open("mysql", stack.MySQLDSN)
	if err != nil {
		fmt.Fprintln(os.Stderr, "integration: open isolated DB:", err)
		return 1
	}
	defer func() {
		httpClient.CloseIdleConnections()
		if err := fixturesDB.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "integration: close isolated DB:", err)
			code = 1
		}
	}()
	var cancel context.CancelFunc
	suiteCtx, cancel = context.WithTimeout(stack.Context, 2*time.Minute)
	defer cancel()
	done := make(chan int, 1)
	go func() { done <- m.Run() }()
	select {
	case code = <-done:
		if suiteCtx.Err() == nil {
			return code
		}
	case <-suiteCtx.Done():
		// Give in-flight HTTP and fixture requests time to observe cancellation.
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
	fmt.Fprintln(os.Stderr, "integration: interrupted:", context.Cause(suiteCtx))
	return 1
}
