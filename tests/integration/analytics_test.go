//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"testing"
	"time"

	"github.com/aliaxy/zero-link/tests/internal/observation"
)

type dailyCounts struct {
	PV, UV int64
}

type snapshot map[string]dailyCounts

type statsQuery struct {
	token string
	id    int64
	since time.Time
}

// Query every UTC day since the first redirect. A missing row is distinct
// from a malformed row or a response for a different link.
func (q statsQuery) read(ctx context.Context, t *testing.T) snapshot {
	t.Helper()
	from, to := q.since.UTC().Format(time.DateOnly), time.Now().UTC().Format(time.DateOnly)
	path := fmt.Sprintf("/admin/links/%d/stats?from=%s&to=%s", q.id, from, to)
	resp := requestWithContext(ctx, t, http.MethodGet, path, nil, q.token)
	assertStatus(t, resp, http.StatusOK)
	var result struct {
		Code string
		Data struct {
			LinkID int64 `json:"link_id"`
			Items  []struct {
				Date   string `json:"stat_date"`
				PV, UV *int64
			}
		}
	}
	decodeJSON(t, resp, &result)
	if result.Code != "SUCCESS" || result.Data.LinkID != q.id || result.Data.Items == nil {
		t.Fatal("invalid stats envelope or wrong link")
	}
	days := make(snapshot)
	for _, row := range result.Data.Items {
		_, duplicate := days[row.Date]
		_, err := time.Parse(time.DateOnly, row.Date)
		if err != nil || row.Date < from || row.Date > to || duplicate ||
			row.PV == nil || row.UV == nil || *row.PV < 1 || *row.UV < 0 || *row.UV > *row.PV {
			t.Fatal("invalid or duplicate daily counts")
		}
		days[row.Date] = dailyCounts{*row.PV, *row.UV}
	}
	return days
}

func (q statsQuery) awaitVisits(t *testing.T, want int64) snapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(suiteCtx, 10*time.Second)
	defer cancel()
	for {
		days := q.read(ctx, t)
		var total int64
		for _, counts := range days {
			if counts.PV > want-total {
				t.Fatalf("PV exceeded %d: %+v", want, days)
			}
			total += counts.PV
		}
		if total == want && ctx.Err() == nil {
			return days
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for PV=%d: got %d (%v)", want, total, ctx.Err())
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (q statsQuery) observeDisabled(t *testing.T, before snapshot) {
	t.Helper()
	result, err := observation.Observe(suiteCtx, func(ctx context.Context) error {
		days := q.read(ctx, t)
		if !maps.Equal(days, before) {
			return fmt.Errorf("daily counts changed: before=%+v after=%+v", before, days)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("lifecycle observe status=200 unchanged_ms=%d samples=%d max_gap_ms=%d",
		result.ElapsedMS, result.Samples, result.MaxGapMS)
}

func TestAnalytics_RedirectCounts(t *testing.T) {
	for _, tc := range []struct {
		name   string
		visits int64
	}{{"single", 1}, {"multiple", 3}} {
		t.Run(tc.name, func(t *testing.T) {
			token := doLogin(t, testAdminUsername, testAdminPassword)
			destination := uniqueURL("analytics-" + tc.name)
			id, code := createLink(t, token, destination)
			stats := statsQuery{token, id, time.Now()}
			for range tc.visits {
				assertRedirect(t, code, destination)
			}
			stats.awaitVisits(t, tc.visits)
		})
	}
}

func TestAnalytics_NoStatsForNewLink(t *testing.T) {
	token := doLogin(t, testAdminUsername, testAdminPassword)
	id, _ := createLink(t, token, uniqueURL("no-stats"))
	stats := statsQuery{token, id, time.Now()}
	if days := stats.read(suiteCtx, t); len(days) != 0 {
		t.Fatal("unexpected daily counts for a new link")
	}
}
