//go:build integration && bench

package benchmark

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/aliaxy/zero-link/tests/internal/testenv"
)

// Use a second stack and a non-hot code.
func TestRedirectQuota(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 9*time.Minute)
	t.Cleanup(cancel)
	s, err := testenv.StartQuotaControl(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	client := testenv.LocalHTTPClient(2 * time.Second)
	t.Cleanup(client.CloseIdleConnections)
	if s.Observation == nil {
		t.Fatal("missing quota fixture")
	}
	quota := s.Observation.RedirectQuota
	if quota != 20 {
		t.Fatalf("control quota = %d", quota)
	}
	// The limiter starts a one-second window on the first request. If a slow
	// burst crosses it, let the key expire before trying a fresh window.
	for attempt := range 3 {
		if attempt > 0 {
			select {
			case <-s.Context.Done():
				t.Fatal(context.Cause(s.Context))
			case <-time.After(1100 * time.Millisecond):
			}
		}
		start := time.Now()
		for i := 1; i <= quota+1; i++ {
			req, err := http.NewRequestWithContext(s.Context, http.MethodGet, s.APIURL+"/b100001", nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			if err := res.Body.Close(); err != nil {
				t.Fatal(err)
			}
			want := http.StatusFound
			if i == quota+1 {
				want = http.StatusTooManyRequests
			}
			if time.Since(start) >= time.Second && (res.StatusCode == http.StatusFound || res.StatusCode == want) {
				break
			}
			if res.StatusCode != want {
				t.Fatalf("request %d: got %d, want %d", i, res.StatusCode, want)
			}
			if i == quota+1 {
				return
			}
		}
	}
	t.Fatal("could not verify redirect quota in one second")
}
