// Package observation defines the timing contract shared by the HTTP suite and report checker.
package observation

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	window = 8 * time.Second
	period = 300 * time.Millisecond
	// Include the immediate reading and the final reading at the window boundary.
	samples = 1 + int((window+period-1)/period)
)

// Result describes the actual spacing of completed checks, in milliseconds.
type Result struct {
	ElapsedMS int64
	Samples   int
	MaxGapMS  int64
}

// Valid rejects sparse reports even if the total observation time was long enough.
func (r Result) Valid() bool {
	return r.Samples == samples && r.ElapsedMS >= window.Milliseconds() &&
		r.ElapsedMS <= (window+2*period).Milliseconds() &&
		r.MaxGapMS >= (r.ElapsedMS-period.Milliseconds())/int64(samples-1) &&
		r.MaxGapMS <= (2*period).Milliseconds()
}

// Observe uses absolute offsets so request latency does not accumulate across the window.
func Observe(ctx context.Context, check func(context.Context) error) (Result, error) {
	start := time.Now()
	last := start
	var result Result
	for i := range samples {
		due := start.Add(min(time.Duration(i)*period, window))
		if delay := time.Until(due); delay > 0 {
			select {
			case <-ctx.Done():
				return Result{}, ctx.Err()
			case <-time.After(delay):
			}
		}
		now := time.Now()
		if now.Sub(due) >= period {
			return Result{}, errors.New("missed observation interval")
		}
		sample, cancel := context.WithTimeout(ctx, period)
		err := check(sample)
		err = errors.Join(err, sample.Err())
		cancel()
		if err != nil {
			return Result{}, fmt.Errorf("sample %d: %w", i+1, err)
		}
		finished := time.Now()
		gap := finished.Sub(last)
		if finished.Sub(now) > period || gap > 2*period {
			return Result{}, fmt.Errorf("sample %d exceeded observation budget", i+1)
		}
		result.Samples++
		result.MaxGapMS = max(result.MaxGapMS, gap.Milliseconds())
		last = finished
	}
	result.ElapsedMS = last.Sub(start).Milliseconds()
	if !result.Valid() {
		return Result{}, errors.New("invalid observation window")
	}
	return result, nil
}
