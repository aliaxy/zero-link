package benchmark

import (
	"bufio"
	"errors"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

type process struct {
	CPUPercent float64
	RSSKiB     int
}

type observation struct {
	Process *process
	Metrics map[string]float64
	Missing []string
}

type sample struct {
	UTC      time.Time
	Stage    string
	API, RPC observation
}

const (
	goroutines = "go_goroutines"
	depth      = "zerolink_analytics_queue_depth"
	drops      = "zerolink_analytics_dropped_total"
	hit        = `zerolink_redirect_requests_total{result="hit"}`
	success    = `zerolink_analytics_events_total{result="success"}`
	resolveOK  = `rpc_server_requests_code_total{code="0",method="/link.v1.LinkService/ResolveShortLink"}`
	visitOK    = `rpc_server_requests_code_total{code="0",method="/link.v1.AnalyticsService/RecordVisit"}`
	eventError = `zerolink_analytics_events_total{result="error"}`
)

// Required RPC counters once the workload has reached the measurement window.
var rpcRequired = []string{hit, success, resolveOK, visitOK}

// Keep only bounded, non-identifying business labels. Never persist the raw scrape.
func metrics(r io.Reader) (map[string]float64, error) {
	m := map[string]float64{}
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		key, value, ok := strings.Cut(lines.Text(), " ")
		if !ok {
			continue
		}
		switch key {
		case goroutines, depth, drops, hit, success, eventError,
			`zerolink_redirect_requests_total{result="miss"}`,
			`zerolink_redirect_requests_total{result="error"}`,
			`zerolink_redirect_requests_total{result="expired"}`,
			`zerolink_redirect_requests_total{result="disabled"}`:
		default:
			if !strings.HasPrefix(key, "rpc_server_requests_code_total{code=") ||
				(!strings.HasSuffix(key, `/RecordVisit"}`) && !strings.HasSuffix(key, `/ResolveShortLink"}`)) {
				continue
			}
		}
		n, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return nil, err
		}
		m[key] = n
	}
	return m, lines.Err()
}

func (o *observation) check(keys ...string) {
	for _, key := range keys {
		if _, ok := o.Metrics[key]; !ok {
			o.Missing = append(o.Missing, key)
		}
	}
}

func missingEvidence(start time.Time, samples []sample) []string {
	missing := map[string]bool{}
	// Every interior slot is mandatory. The last tick can race generator exit.
	const interiorTicks = int((loadDuration - time.Nanosecond) / sampleInterval)
	if len(samples) < interiorTicks+2 ||
		samples[0].Stage != "initial" || samples[len(samples)-1].Stage != "final" ||
		samples[0].UTC.After(start) {
		missing["traffic sample"] = true
	}
	for i, s := range samples {
		if i > 0 && !s.UTC.After(samples[i-1].UTC) {
			missing["sample order"] = true
		}
		if i > 0 && i < len(samples)-1 {
			offset := time.Duration(i) * sampleInterval
			if s.Stage != stageAt(offset) || s.UTC.Sub(start.Add(offset)).Abs() >= sampleInterval/2 {
				missing["sampling gap"] = true
			}
		}
		if s.API.Process == nil || s.RPC.Process == nil {
			missing["process sample"] = true
		}
		for _, m := range []map[string]float64{s.API.Metrics, s.RPC.Metrics} {
			if _, ok := m[goroutines]; !ok {
				missing[goroutines] = true
			}
		}
		if s.Stage == "measurement" || s.Stage == "final" {
			if _, ok := s.API.Metrics[depth]; !ok {
				missing[depth] = true
			}
			for _, key := range rpcRequired {
				if _, ok := s.RPC.Metrics[key]; !ok {
					missing[key] = true
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(missing))
}

func evaluate(t traffic, l ledger, start time.Time, samples []sample) error {
	var issues []error
	if t.Warmup.invalid() || t.Measurement.invalid() {
		issues = append(issues, errors.New("invalid load"))
	}
	if t.Warmup.unexpected() || t.Measurement.unexpected() {
		issues = append(issues, errors.New("unexpected responses"))
	}
	if l.Resolved == nil || !*l.Resolved {
		issues = append(issues, errors.New("unresolved accounting"))
	}
	if t.MeasurementMS == nil || len(missingEvidence(start, samples)) > 0 {
		issues = append(issues, errors.New("incomplete evidence"))
	}
	return errors.Join(issues...)
}
