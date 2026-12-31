package observation

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestObservation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var times []time.Duration
		result, err := Observe(t.Context(), func(context.Context) error {
			times = append(times, time.Since(start))
			time.Sleep(10 * time.Millisecond)
			return nil
		})
		if err != nil || !result.Valid() || result.Samples != len(times) || len(times) != 28 {
			t.Fatalf("observation: %+v, err=%v", result, err)
		}
		if times[0] != 0 || times[len(times)-1] != 8*time.Second || result.MaxGapMS != 300 {
			t.Fatalf("expected immediate, periodic and final samples: %v", times)
		}
	})
}

func TestObservationRejectsGaps(t *testing.T) {
	for _, tc := range []struct {
		name  string
		check func(context.Context) error
	}{
		{"stalled", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }},
		{"late success", func(context.Context) error { time.Sleep(8200 * time.Millisecond); return nil }},
		{"failed query", func(context.Context) error { return errors.New("failed query") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				if _, err := Observe(t.Context(), tc.check); err == nil {
					t.Fatal("unreliable observation accepted")
				}
			})
		})
	}
}
