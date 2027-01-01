package benchmark

import (
	"strings"
	"testing"
	"time"
)

func healthy() (traffic, ledger, []sample) {
	phaseOK := func(n int) phase {
		return phase{Scheduled: n, Started: n, Completed: n, Iterations: n, Status: map[int]int{302: n}, Exact: n}
	}
	load := traffic{Warmup: phaseOK(3000), Measurement: phaseOK(6000), MeasurementMS: &latency{1, 2, 3}}
	l := ledger{Initial: &counts{}}
	l.observe(&load, counts{Warmup: 3000, Measurement: 6000, Events: 9000, DailyPV: 9000})
	var samples []sample
	for i := range 19 {
		stage := "measurement"
		switch {
		case i == 0:
			stage = "initial"
		case i < 6:
			stage = "warmup"
		case i == 18:
			stage = "final"
		}
		samples = append(samples, sample{
			Stage: stage, UTC: time.Unix(int64(i*5), 0),
			API: observation{Process: &process{}, Metrics: map[string]float64{goroutines: 8, depth: 0}},
			RPC: observation{
				Process: &process{},
				Metrics: map[string]float64{goroutines: 9, hit: 10, success: 10, resolveOK: 10, visitOK: 10},
			},
		})
	}
	return load, l, samples
}

func TestEvaluate(t *testing.T) {
	load, account, samples := healthy()
	if err := evaluate(load, account, samples[0].UTC, samples); err != nil {
		t.Fatal(err)
	}
	if err := evaluate(load, account, samples[0].UTC, samples[:len(samples)-1]); err == nil {
		t.Fatal("accepted missing final sample")
	}
	for _, test := range []struct {
		name, want string
		change     func(*phase, []sample)
	}{
		{"wrong location", "unexpected responses", func(p *phase, _ []sample) { p.Exact--; p.WrongLocation++ }},
		{"dropped iteration", "invalid load", func(p *phase, _ []sample) { p.Dropped++ }},
		{"incomplete iteration", "invalid load", func(p *phase, _ []sample) { p.Iterations-- }},
		{"missing CPU", "incomplete evidence", func(_ *phase, s []sample) { s[1].API.Process = nil }},
		{"missing gauge", "incomplete evidence", func(_ *phase, s []sample) { delete(s[6].API.Metrics, depth) }},
		{"missing RPC", "incomplete evidence", func(_ *phase, s []sample) { delete(s[6].RPC.Metrics, visitOK) }},
		{"collection gap", "incomplete evidence", func(_ *phase, s []sample) { s[2].UTC = s[2].UTC.Add(time.Minute) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			load, l, s := healthy()
			test.change(&load.Measurement, s)
			if err := evaluate(load, l, s[0].UTC, s); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestCompareUsesAllRedirectsAndBothPhases(t *testing.T) {
	load, _, _ := healthy()
	load.Measurement.Exact--
	load.Measurement.WrongLocation++
	l := ledger{Initial: &counts{Events: 2, DailyPV: 3}}
	c := counts{Warmup: 2999, Measurement: 6001, Events: 9002, DailyPV: 9002}
	l.observe(&load, c)
	if *l.Resolved || *l.ObservedMinusCommitted != (gaps{Warmup: 1, Measurement: -1, DailyPV: 1}) {
		t.Fatal("opposing phase differences or PV gap lost")
	}
	c.Warmup++
	c.Measurement--
	c.DailyPV++
	l.observe(&load, c)
	if !*l.Resolved {
		t.Fatal("wrong location still counts as 302")
	}
}

func TestReadTraffic(t *testing.T) {
	const input = `{"type":"Point","metric":"http_req_duration","data":{"value":999,"tags":{"scenario":"warmup"}}}
{"type":"Point","metric":"bench_started","data":{"value":1,"tags":{"scenario":"measurement"}}}
{"type":"Point","metric":"bench_completed", "data":{"value":1,"tags":{"scenario":"measurement","response":"302"}}}
{"type":"Point","metric":"http_req_duration","data":{"value":5,"tags":{"scenario":"measurement"}}}
{"type":"Point","metric":"dropped_iterations","data":{"value":2,"tags":{"scenario":"warmup"}}}
{"type":"Point","metric":"bench_completed", "data":{"value":1,"tags":{"scenario":"warmup","response":"0"}}}`
	got, err := readTraffic(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if got.Measurement.WrongLocation != 1 || got.Measurement.Started != 1 || got.Measurement.Status[302] != 1 ||
		got.Warmup.Dropped != 2 || got.Warmup.TransportErrors != 1 || *got.MeasurementMS != (latency{5, 5, 5}) {
		t.Fatalf("bad phase accounting: %+v", got)
	}
	if _, err := readTraffic(strings.NewReader("")); err == nil {
		t.Fatal("accepted empty input")
	}
}

func TestMissingCounterIsNotZero(t *testing.T) {
	m, err := metrics(strings.NewReader("go_goroutines 7\n" + depth + " 0\nother 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	o := observation{Process: &process{}, Metrics: m}
	o.check(goroutines, depth, drops)
	if len(o.Missing) != 1 || o.Missing[0] != drops || len(m) != 2 {
		t.Fatalf("bad missing series: %+v", o)
	}
}

func TestMidnightGapDoesNotCancel(t *testing.T) {
	load, l, _ := healthy()
	c := *l.Final
	c.ByDate = map[string]dayCounts{
		"2026-12-31": {Events: 3000, DailyPV: 2999},
		"2027-01-01": {Events: 6000, DailyPV: 6001},
	}
	l.observe(&load, c)
	if *l.Resolved || l.EventMinusPVByDate["2026-12-31"] != 1 || l.EventMinusPVByDate["2027-01-01"] != -1 {
		t.Fatal("opposing UTC date differences lost")
	}
}

func TestRejectCorruptTraffic(t *testing.T) {
	const complete = `{"type":"Point","metric":"bench_completed",` +
		`"data":{"value":1,"tags":{"scenario":"measurement","response":"302","exact":"true"}}}
{"type":"Point","metric":"http_req_duration","data":{"value":0,"tags":{"scenario":"measurement"}}}
`
	if _, err := readTraffic(strings.NewReader(complete)); err != nil {
		t.Fatal("real zero duration rejected", err)
	}
	for _, bad := range []string{"", `"value":null,`, `"value":-1,`} {
		if _, err := readTraffic(strings.NewReader(strings.Replace(complete, `"value":0,`, bad, 1))); err == nil {
			t.Errorf("accepted invalid duration %q", bad)
		}
	}
	for _, metric := range []string{"bench_started", "iterations", "dropped_iterations"} {
		for _, bad := range []string{"null", "-1", "0.5", "1e21"} {
			counter := `{"type":"Point","metric":"` + metric + `","data":{"value":` + bad + `,"tags":{"scenario":"warmup"}}}`
			if _, err := readTraffic(strings.NewReader(complete + counter)); err == nil {
				t.Errorf("accepted %s value %s", metric, bad)
			}
		}
	}
	if _, err := readTraffic(strings.NewReader(complete + `{"type":`)); err == nil {
		t.Fatal("accepted truncated JSON")
	}
}

func TestSampleSlots(t *testing.T) {
	load, account, samples := healthy()
	// A valid extra tick at the end must not replace an interior tick.
	last := samples[len(samples)-1]
	last.Stage = "measurement"
	samples[len(samples)-1] = last
	last.Stage = "final"
	last.UTC = last.UTC.Add(time.Second)
	samples = append(samples, last)
	samples[8].UTC = samples[8].UTC.Add(-time.Millisecond)
	if err := evaluate(load, account, samples[0].UTC, samples); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"missing", "duplicate", "reordered", "wrong phase"} {
		s := append([]sample(nil), samples...)
		switch mode {
		case "missing":
			s = append(s[:7], s[8:]...)
		case "duplicate":
			s[7] = s[8]
		case "reordered":
			s[7], s[8] = s[8], s[7]
		case "wrong phase":
			s[7].Stage = "warmup"
		}
		if evaluate(load, account, samples[0].UTC, s) == nil {
			t.Errorf("accepted %s sample", mode)
		}
	}
}

func TestUnknownAccountingRetainsSnapshot(t *testing.T) {
	load, account, _ := healthy()
	load.Measurement.Iterations--
	for _, input := range []*traffic{nil, &load} {
		account.observe(input, counts{Events: 7})
		if account.Final == nil || account.Final.Events != 7 || account.Resolved != nil ||
			account.ObservedMinusCommitted != nil || account.EventMinusPVByDate != nil {
			t.Fatal("incomplete evidence must retain SQL counts without claiming a comparison")
		}
	}
}

func TestBoundaryTickJitter(t *testing.T) {
	for _, delta := range []time.Duration{-time.Millisecond, 0, time.Millisecond} {
		if stageAt(warmupDuration+delta) != "measurement" || stageAt(warmupDuration-sampleInterval+delta) != "warmup" {
			t.Fatalf("ticker drift %v changed the scheduled phase", delta)
		}
	}
}
