//go:build bench

package benchmark

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const drainLimit = 30 * time.Second

// A single statement observes a consistent snapshot. Summing every date accounts for UTC midnight.
func snapshot(ctx context.Context, db *sql.DB) (c counts, err error) {
	const query = `WITH target AS (SELECT id FROM short_link WHERE code=?), daily AS (
		SELECT DATE(visited_at) AS day, COUNT(*) AS events, 0 AS pv,
		       SUM(user_agent='zero-link-bench/warmup') AS warm,
		       SUM(user_agent='zero-link-bench/measurement') AS measured
		FROM visit_event JOIN target ON link_id=target.id GROUP BY DATE(visited_at)
		UNION ALL
		SELECT stat_date,0,pv,0,0 FROM link_daily_stat JOIN target ON link_id=target.id
	)
	SELECT COALESCE(DATE_FORMAT(day,'%Y-%m-%d'),''),COALESCE(SUM(events),0),
	       COALESCE(SUM(pv),0),COALESCE(SUM(warm),0),COALESCE(SUM(measured),0)
	FROM target LEFT JOIN daily ON TRUE GROUP BY day`
	rows, err := db.QueryContext(ctx, query, hotCode)
	if err != nil {
		return counts{}, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var date string
		var d dayCounts
		if err := rows.Scan(&date, &d.Events, &d.DailyPV, &d.Warmup, &d.Measurement); err != nil {
			return counts{}, err
		}
		if c.ByDate == nil {
			c.ByDate = map[string]dayCounts{}
		}
		if date != "" {
			c.ByDate[date] = d
		}
		c.DailyPV += d.DailyPV
		c.Events += d.Events
		c.Warmup += d.Warmup
		c.Measurement += d.Measurement
	}
	if err := rows.Err(); err != nil {
		return counts{}, err
	}
	if c.ByDate == nil {
		return counts{}, errors.New("seeded target missing")
	}
	return c, nil
}

func (l *ledger) drain(ctx context.Context, stop time.Time, t *traffic, db *sql.DB) error {
	defer func() { l.WaitMS = time.Since(stop).Milliseconds() }()
	ctx, cancel := context.WithDeadline(ctx, stop.Add(drainLimit))
	defer cancel()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		c, err := snapshot(ctx, db)
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		l.observe(t, c)
		if l.Resolved == nil || *l.Resolved {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
