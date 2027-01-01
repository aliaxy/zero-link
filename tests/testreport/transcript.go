package main

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/aliaxy/zero-link/tests/internal/observation"
)

// Accept only canonical lines. Free-form test output must never reach the summary.
func validateTranscript(lines []string) error {
	start := []string{
		"login status=200 cookie=true", "refresh status=200 rotated=true",
		"create status=200", "details status=200 destination_match=true",
		"redirect_1 status=302 destination_match=true", "redirect_2 status=302 destination_match=true",
	}
	stop := []string{"disable status=200", "blocked status=403"}
	finish := []string{"logout status=200 deleted=true", "revoked status=401"}
	if len(lines) < len(finish) || !slices.Equal(lines[len(lines)-len(finish):], finish) {
		return errors.New("missing session revocation")
	}
	last := len(lines) - len(finish) - 1
	end := last - len(stop)
	if end <= len(start) || !slices.Equal(lines[:len(start)], start) || !slices.Equal(lines[end:last], stop) {
		return errors.New("incomplete or invalid lifecycle transcript")
	}

	const daily = "stats status=200 day=%s pv=%d uv=%d"
	var previous time.Time
	total := 0
	for i, line := range lines[len(start):end] {
		var date string
		var pv, uv int
		if _, err := fmt.Sscanf(line, daily, &date, &pv, &uv); err != nil || line != fmt.Sprintf(daily, date, pv, uv) {
			return errors.New("malformed daily stats")
		}
		day, err := time.Parse(time.DateOnly, date)
		if err != nil || (i > 0 && !day.Equal(previous.AddDate(0, 0, 1))) ||
			pv < 1 || pv > 2-total || uv < 0 || uv > pv {
			return errors.New("invalid daily stats")
		}
		total += pv
		previous = day
	}
	if total != 2 {
		return errors.New("incomplete PV total")
	}

	const timing = "observe status=200 unchanged_ms=%d samples=%d max_gap_ms=%d"
	var r observation.Result
	_, err := fmt.Sscanf(lines[last], timing, &r.ElapsedMS, &r.Samples, &r.MaxGapMS)
	if err != nil || !r.Valid() || lines[last] != fmt.Sprintf(timing, r.ElapsedMS, r.Samples, r.MaxGapMS) {
		return errors.New("invalid observation window")
	}
	return nil
}
