package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/pageview"
)

// UsagePageViewCount is how many times a route's page was opened.
type UsagePageViewCount struct {
	Route string
	Views int
}

// utcDay is t's UTC date, as page_views.day takes it.
func utcDay(t time.Time) string { return t.UTC().Format(time.DateOnly) }

// RecordPageView counts one view of route on at's UTC day. The caller
// checks route (pageview.Check): the table bounds its length only.
func (s *Store) RecordPageView(ctx context.Context, route string, at time.Time) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO page_views (route, day, views) VALUES ($1, $2::date, 1)
		ON CONFLICT (route, day) DO UPDATE SET views = page_views.views + 1`, route, utcDay(at))
	return err
}

// PrunePageViews deletes the counts of the days past
// pageview.RetentionDays before now's UTC day (that day the first one
// kept).
func (s *Store) PrunePageViews(ctx context.Context, now time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM page_views WHERE day <= $1::date - $2::int`,
		utcDay(now), pageview.RetentionDays)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// usagePageViews sums the page views of the UTC days after Since's up
// to Until's included (a window of n days from now: the last n days,
// today's so far included), by route, the most viewed first. Views are
// on no project: a window of one project has none.
func usagePageViews(ctx context.Context, tx pgx.Tx, w UsageWindow) ([]UsagePageViewCount, error) {
	if w.Project != "" {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT route, sum(views)::bigint AS n FROM page_views
		WHERE day > $1::date AND day <= $2::date GROUP BY route ORDER BY n DESC, route`,
		utcDay(w.Since), utcDay(w.Until))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (UsagePageViewCount, error) {
		var c UsagePageViewCount
		return c, r.Scan(&c.Route, &c.Views)
	})
}
