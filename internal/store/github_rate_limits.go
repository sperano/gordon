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

// RecordGitHubRateLimits replaces each reading's resource's row with it,
// in one statement: a reading older than the row it would replace (a
// slower replica's) is dropped.
func (s *Store) RecordGitHubRateLimits(ctx context.Context, limits []GitHubRateLimit) error {
	b := &pgx.Batch{}
	for _, l := range limits {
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
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (GitHubRateLimit, error) {
		var l GitHubRateLimit
		err := r.Scan(&l.Resource, &l.Limit, &l.Remaining, &l.Used, &l.ResetsAt, &l.ReadAt)
		l.ResetsAt, l.ReadAt = l.ResetsAt.UTC(), l.ReadAt.UTC()
		return l, err
	})
}
