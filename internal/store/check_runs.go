package store

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// CheckOpenThreshold is how long a check run may stay unfinished before
// LongOpenChecks counts it: far longer than any reviewer or CI run.
const CheckOpenThreshold = time.Hour

// CheckReadFreshness is how recent the last read of a pull request's
// unfinished checks must be for LongOpenChecks to count them, and past
// which PruneUnfinishedChecks deletes them: many readiness reconcile
// intervals, so an open head is read again well within it, and a pull
// request closed since (no longer read) soon drops out.
const CheckReadFreshness = time.Hour

// reviewCheckPrefix starts a reviewer's check run name (review/<name>).
const reviewCheckPrefix = "review/"

// UnfinishedCheck is a check run read unfinished on a head, and when it
// started.
type UnfinishedCheck struct {
	Name    string
	Started time.Time
}

// RecordUnfinishedChecks replaces the unfinished check runs recorded for
// a pull request with checks, read on its head now (none: it has none,
// or it is no readiness candidate any more, or its read failed); of two
// checks of one name, the first stands. Concurrent replaces of one pull
// request are serialized.
func (s *Store) RecordUnfinishedChecks(ctx context.Context, repo string, number int, head string,
	checks []UnfinishedCheck) error {
	names, starts := make([]string, len(checks)), make([]time.Time, len(checks))
	for i, c := range checks {
		names[i], starts[i] = c.Name, c.Started
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Two reads of one pull request replace its rows one after the
		// other, never mixed.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text || '#' || $2::integer, 0))`,
			repo, number); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM unfinished_check_runs WHERE repository = $1 AND number = $2`,
			repo, number); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO unfinished_check_runs (repository, number, name, head_sha, started_at)
			SELECT $1, $2, name, $3, started FROM unnest($4::text[], $5::timestamptz[]) AS t(name, started)
			ON CONFLICT (repository, number, name) DO NOTHING`, repo, number, head, names, starts)
		return err
	})
}

// LongOpenChecks counts the recorded unfinished check runs started more
// than CheckOpenThreshold ago and read within CheckReadFreshness: the
// reviewers' (review/<name>) and the others.
func (s *Store) LongOpenChecks(ctx context.Context) (review, other int64, err error) {
	rows, err := s.pool.Query(ctx, `SELECT name FROM unfinished_check_runs
		WHERE started_at < now() - make_interval(secs => $1) AND read_at > now() - make_interval(secs => $2)`,
		CheckOpenThreshold.Seconds(), CheckReadFreshness.Seconds())
	if err != nil {
		return 0, 0, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, n := range names {
		if strings.HasPrefix(n, reviewCheckPrefix) {
			review++
		} else {
			other++
		}
	}
	return review, other, err
}

// PruneUnfinishedChecks deletes the unfinished check runs not read
// within CheckReadFreshness.
func (s *Store) PruneUnfinishedChecks(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM unfinished_check_runs WHERE read_at < now() - make_interval(secs => $1)`,
		CheckReadFreshness.Seconds())
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
