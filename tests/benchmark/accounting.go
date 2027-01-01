// Package benchmark runs the isolated M0 redirect workload and evaluates its evidence.
package benchmark

type dayCounts struct{ Warmup, Measurement, Events, DailyPV int }

type counts struct {
	dayCounts
	ByDate map[string]dayCounts
}

type (
	gaps   = dayCounts
	ledger struct {
		Initial, Final         *counts
		ObservedMinusCommitted *gaps
		WaitMS                 int64
		Resolved               *bool
		EventMinusPVByDate     map[string]int
	}
)

// observe always retains SQL evidence. Null gaps and resolution mean the
// generator did not provide trustworthy totals to compare against.
func (l *ledger) observe(t *traffic, c counts) {
	l.Final = &c
	if t == nil || !t.Warmup.complete() || !t.Measurement.complete() {
		l.Resolved, l.ObservedMinusCommitted, l.EventMinusPVByDate = nil, nil, nil
		return
	}
	warmup302, measurement302 := t.Warmup.Status[302], t.Measurement.Status[302]
	initial := l.Initial
	total302 := warmup302 + measurement302
	diff := gaps{
		Warmup:      warmup302 - (c.Warmup - initial.Warmup),
		Measurement: measurement302 - (c.Measurement - initial.Measurement),
		Events:      total302 - (c.Events - initial.Events),
		DailyPV:     total302 - (c.DailyPV - initial.DailyPV),
	}
	l.ObservedMinusCommitted = &diff
	resolved := diff == (gaps{})
	l.EventMinusPVByDate = make(map[string]int)
	for date, d := range initial.ByDate {
		l.EventMinusPVByDate[date] = d.DailyPV - d.Events
	}
	for date, d := range c.ByDate {
		l.EventMinusPVByDate[date] += d.Events - d.DailyPV
	}
	for _, gap := range l.EventMinusPVByDate {
		if gap != 0 {
			resolved = false
		}
	}
	l.Resolved = &resolved
}
