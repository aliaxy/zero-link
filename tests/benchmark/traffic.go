package benchmark

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
)

type phase struct {
	Seconds, Scheduled, Started, Completed, Iterations, Dropped int
	Status                                                      map[int]int
	Exact, WrongLocation, TransportErrors                       int
	CorrectPerSecond                                            float64
}

type latency struct{ P50, P95, P99 float64 }

type traffic struct {
	Warmup, Measurement phase
	MeasurementMS       *latency
}

func (p *phase) complete() bool {
	return p.Scheduled > 0 && p.Started+p.Dropped == p.Scheduled &&
		p.Started == p.Completed && p.Iterations == p.Completed
}

func (p *phase) invalid() bool {
	return !p.complete() || p.Dropped != 0
}

func (p *phase) unexpected() bool {
	return p.Completed != p.Exact || p.WrongLocation != 0 || p.TransportErrors != 0
}

// Consume the native k6 JSON stream. Scenario tags follow requests across the 30s boundary.
func readTraffic(r io.Reader) (traffic, error) {
	t := traffic{
		Warmup:      scheduledPhase(warmupSeconds),
		Measurement: scheduledPhase(measurementSeconds),
	}
	phases := map[string]*phase{"warmup": &t.Warmup, "measurement": &t.Measurement}
	var durations []float64
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		var point struct {
			Type, Metric string
			Data         struct {
				Value *float64
				Tags  struct{ Scenario, Response, Exact string }
			}
		}
		if err := json.Unmarshal(lines.Bytes(), &point); err != nil {
			return t, fmt.Errorf("k6 JSON: %w", err)
		}
		if point.Type != "Point" {
			continue
		}
		d := point.Data
		p := phases[d.Tags.Scenario]
		switch point.Metric {
		case "http_req_duration":
			if p == nil || d.Value == nil || *d.Value < 0 {
				return t, errors.New("invalid k6 duration")
			}
			if p == &t.Measurement {
				durations = append(durations, *d.Value)
			}
		case "dropped_iterations":
			if p == nil || d.Value == nil || *d.Value < 1 || *d.Value != math.Trunc(*d.Value) ||
				*d.Value > float64(p.Scheduled) {
				return t, errors.New("invalid dropped iteration count")
			}
			p.Dropped += int(*d.Value)
		case "bench_started", "iterations", "bench_completed":
			if p == nil || d.Value == nil || *d.Value != 1 {
				return t, errors.New("invalid k6 unit counter")
			}
			if point.Metric == "bench_started" {
				p.Started++
				continue
			}
			if point.Metric == "iterations" {
				p.Iterations++
				continue
			}
			status, err := strconv.Atoi(d.Tags.Response)
			if err != nil || (status != 0 && (status < 100 || status > 599)) {
				return t, errors.New("invalid k6 response counter")
			}
			p.Completed++
			p.Status[status]++
			switch {
			case status == 0:
				p.TransportErrors++
			case status == 302 && d.Tags.Exact == "true":
				p.Exact++
			case status == 302:
				p.WrongLocation++
			}
		}
	}
	if err := lines.Err(); err != nil {
		return t, err
	}
	for _, p := range []*phase{&t.Warmup, &t.Measurement} {
		p.CorrectPerSecond = float64(p.Exact) / float64(p.Seconds)
	}
	if len(durations) == 0 || len(durations) != t.Measurement.Completed {
		return t, errors.New("missing measurement latency samples")
	}
	slices.Sort(durations)
	percentile := func(q float64) float64 { return durations[int(math.Ceil(q*float64(len(durations))))-1] }
	t.MeasurementMS = &latency{percentile(.50), percentile(.95), percentile(.99)}
	return t, nil
}
