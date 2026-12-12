package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// GitHubRateLimit is the latest reading of one resource of the GitHub App
// installation's API rate limit (github_rate_limits).
type GitHubRateLimit struct {
	// Resource is GitHub's name for the budget: core, graphql.
	Resource               string
	Limit, Remaining, Used int
	ResetsAt               time.Time
	// ReadAt is when the worker read it.
	ReadAt time.Time
}

// GitHubRateLimitRetention is how long a reading stays in the history
// (github_rate_limit_readings) after a newer one of its resource: longer
// than GitHub's hour-long window, so the history spans a whole one.
const GitHubRateLimitRetention = 3 * time.Hour

// RecordGitHubRateLimits replaces each reading's resource's row with it,
// in one statement: a reading older than the row it would replace (a
// slower replica's) is dropped. Each reading also joins its resource's
// history, which loses the readings older than GitHubRateLimitRetention
// before it.
func (s *Store) RecordGitHubRateLimits(ctx context.Context, limits []GitHubRateLimit) error {
	b := &pgx.Batch{}
	for _, l := range limits {
		b.Queue(`INSERT INTO github_rate_limit_readings (resource, read_at, "limit", remaining, used, resets_at)
			VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (resource, read_at) DO NOTHING`,
			l.Resource, l.ReadAt, l.Limit, l.Remaining, l.Used, l.ResetsAt)
		b.Queue(`DELETE FROM github_rate_limit_readings WHERE resource = $1 AND read_at < $2`,
			l.Resource, l.ReadAt.Add(-GitHubRateLimitRetention))
		b.Queue(`INSERT INTO github_rate_limits AS g (resource, "limit", remaining, used, resets_at, read_at)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (resource) DO UPDATE SET "limit" = EXCLUDED."limit", remaining = EXCLUDED.remaining,
				used = EXCLUDED.used, resets_at = EXCLUDED.resets_at, read_at = EXCLUDED.read_at
			WHERE g.read_at <= EXCLUDED.read_at`,
			l.Resource, l.Limit, l.Remaining, l.Used, l.ResetsAt, l.ReadAt)
	}
	return s.pool.SendBatch(ctx, b).Close()
}

// GitHubRateLimits are the latest readings, by resource.
func (s *Store) GitHubRateLimits(ctx context.Context) ([]GitHubRateLimit, error) {
	rows, err := s.pool.Query(ctx, `SELECT resource, "limit", remaining, used, resets_at, read_at
		FROM github_rate_limits ORDER BY resource`)
	if err != nil {
		return nil, err
	}
	return collectRateLimits(rows)
}

// GitHubRateLimitHistory are each resource's latest perResource readings
// of the history, by resource, oldest first.
func (s *Store) GitHubRateLimitHistory(ctx context.Context, perResource int) ([]GitHubRateLimit, error) {
	rows, err := s.pool.Query(ctx, `SELECT resource, "limit", remaining, used, resets_at, read_at FROM (
			SELECT *, row_number() OVER (PARTITION BY resource ORDER BY read_at DESC) AS n
			FROM github_rate_limit_readings) r
		WHERE n <= $1 ORDER BY resource, read_at`, perResource)
	if err != nil {
		return nil, err
	}
	return collectRateLimits(rows)
}

func collectRateLimits(rows pgx.Rows) ([]GitHubRateLimit, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (GitHubRateLimit, error) {
		var l GitHubRateLimit
		err := r.Scan(&l.Resource, &l.Limit, &l.Remaining, &l.Used, &l.ResetsAt, &l.ReadAt)
		l.ResetsAt, l.ReadAt = l.ResetsAt.UTC(), l.ReadAt.UTC()
		return l, err
	})
}
