package store

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/kelos"
)

// LimitStop is a run's stop at its account's subscription limit, as its
// Task's outputs (the agent image's limit_capture.py) reported it.
type LimitStop struct {
	// Type is the limit-type output (five_hour, weekly), "" without one.
	Type string
	// ResetsAt is the limit-resets-at output as stored (epoch seconds),
	// "" without one.
	ResetsAt string
	// At is the Task's completion, else when Gordon recorded it (a Task
	// with no completion time, which the limit restart still restarts).
	At time.Time
}

// AccountActivity is what the completions since a time tell of one
// account (a credential Secret): its latest limit stop of each limit
// type, newest first, and its latest run that succeeded (nil for none).
type AccountActivity struct {
	Credential  string
	Stops       []LimitStop
	LastSuccess *time.Time
}

// AccountActivitySince reads each account's activity among the runs
// completed since since, ordered by credential: only accounts a
// completion names (a runner without a credential has none). A limit stop
// is a failed completion carrying a limit output; a stop known only from
// the agent's answer is not one (the answer is not stored). A completion
// with no completion time counts at its recorded_at.
func (s *Store) AccountActivitySince(ctx context.Context, since time.Time) ([]AccountActivity, error) {
	rows, err := s.pool.Query(ctx, `
		WITH done AS (
			SELECT credential, phase, results, coalesce(completed_at, recorded_at) AS at
			FROM run_completions WHERE credential <> '')
		SELECT credential, at, false, coalesce(results ->> $2::text, ''), coalesce(results ->> $3::text, '') FROM (
			SELECT DISTINCT ON (credential, coalesce(results ->> $2::text, '')) credential, at, results
			FROM done
			WHERE at >= $1 AND phase = $4 AND (results ? $2::text OR results ? $3::text)
			ORDER BY credential, coalesce(results ->> $2::text, ''), at DESC) stops
		UNION ALL
		SELECT credential, max(at), true, '', '' FROM done
		WHERE at >= $1 AND phase = $5
		GROUP BY credential`,
		since, kelos.ResultLimitType, kelos.ResultLimitResetsAt, kelos.PhaseFailed, kelos.PhaseSucceeded)
	if err != nil {
		return nil, err
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (accountRow, error) {
		var r accountRow
		err := row.Scan(&r.credential, &r.at, &r.success, &r.stop.Type, &r.stop.ResetsAt)
		return r, err
	})
	if err != nil {
		return nil, err
	}
	return groupActivity(found), nil
}

// accountRow is one row of AccountActivitySince's query: a limit stop or
// an account's latest success.
type accountRow struct {
	credential string
	at         time.Time
	success    bool
	stop       LimitStop
}

// groupActivity folds the rows into one AccountActivity per credential,
// ordered by credential, each one's stops newest first (then by type).
func groupActivity(rows []accountRow) []AccountActivity {
	byCredential := map[string]*AccountActivity{}
	var out []AccountActivity
	for _, r := range rows {
		a, ok := byCredential[r.credential]
		if !ok {
			a = &AccountActivity{Credential: r.credential}
			byCredential[r.credential] = a
		}
		if r.success {
			at := r.at
			a.LastSuccess = &at
			continue
		}
		stop := r.stop
		stop.At = r.at
		a.Stops = append(a.Stops, stop)
	}
	for _, a := range byCredential {
		slices.SortFunc(a.Stops, func(x, y LimitStop) int {
			return cmp.Or(y.At.Compare(x.At), cmp.Compare(x.Type, y.Type))
		})
		out = append(out, *a)
	}
	slices.SortFunc(out, func(x, y AccountActivity) int { return cmp.Compare(x.Credential, y.Credential) })
	return out
}
