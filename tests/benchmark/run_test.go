//go:build bench

package benchmark

import (
	"testing"
	"time"
)

func TestGeneratorStartFailureHasDeadlineOrigin(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	started := time.Now()
	stopped, err := runGenerator(t.Context(), t.TempDir(), "http://127.0.0.1")
	if err == nil || stopped.Before(started) || stopped.After(time.Now()) {
		t.Fatalf("missing generator must still allow a bounded final snapshot, got %v, %v", stopped, err)
	}
}
