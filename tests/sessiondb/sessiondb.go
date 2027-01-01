//go:build integration

// Package sessiondb gives service integration tests access to an isolated MySQL
// pair of connections without exposing container credentials outside tests/.
package sessiondb

import (
	"database/sql"
	"os"
	"testing"

	"github.com/aliaxy/zero-link/tests/internal/testenv"
)

// Open returns two independent pools pointing at the same disposable database.
func Open(t *testing.T, migrations string) (*sql.DB, *sql.DB) {
	t.Helper()
	stores, err := testenv.Start(t.Context(), os.DirFS(migrations))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := stores.Close(); err != nil {
			t.Error(err)
		}
	})
	open := func() *sql.DB {
		db, err := sql.Open("mysql", stores.MySQL.FormatDSN())
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		return db
	}
	return open(), open()
}
