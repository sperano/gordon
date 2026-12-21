package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Queues.
const (
	QueueInbox   = "inbox"
	QueueActions = "actions"
)

// QueueStat is the depth and oldest age of one queue state.
type QueueStat struct {
	Queue string
	State string
	Count int64
	// OldestAge is the age of the oldest row in that state.
	OldestAge time.Duration
}

// QueueHeld is the queue state QueueStats reports for a pending action
// waiting by design: under a limit hold (ActionDefer with a limit, still
// before its next attempt) or behind its prerequisite (its After not
// done yet). Its age runs from when the hold began, or, behind a
// prerequisite, from the action's creation.
const QueueHeld = "held"

// QueueStats reports every unfinished state (and the dead letters) of
// both queues; done rows are history, not depth. A pending action is
// reported under QueueHeld while it waits by design, so the pending age
// measures the backlog alone: the oldest due time (its next attempt, or
// its prerequisite's end when later) of a pending action the worker
// could claim, never in the future. An action dead-lettered more than
// deadLetterRetention ago is history too: the owner was alerted for
// that long, and an old dead letter would otherwise hide a new one for
// good. The row stays (its key still deduplicates); a retention of 0 or
// less counts every dead letter.
func (s *Store) QueueStats(ctx context.Context, deadLetterRetention time.Duration) ([]QueueStat, error) {
	rows, err := s.pool.Query(ctx, queueStatsSQL, deadLetterRetention.Seconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (QueueStat, error) {
		var q QueueStat
		var age float64
		err := r.Scan(&q.Queue, &q.State, &q.Count, &age)
		q.OldestAge = time.Duration(age * float64(time.Second))
		return q, err
	})
}

// queueStatsSQL is QueueStats' query: each unfinished action with
// whether it waits behind its prerequisite and when that prerequisite
// ended, then its reported state and the time its age runs from.
const queueStatsSQL = `
	WITH unfinished AS (
		SELECT a.state, a.created_at, a.next_attempt_at, a.held_since,
			a.after_key <> '' AND (d.state IS DISTINCT FROM 'done'
				OR d.last_error LIKE '` + cancelledPrefix + `%') AS waiting,
			d.finished_at AS after_done_at
		FROM actions a
		LEFT JOIN actions d ON a.after_key <> '' AND d.inbox_id = a.inbox_id AND d.key = a.after_key
		WHERE a.state <> 'done'
		  AND (a.state <> 'failed' OR $1::float8 <= 0
		       OR coalesce(a.finished_at, a.created_at) >= now() - make_interval(secs => $1::float8))
	), classified AS (
		SELECT CASE WHEN state = 'pending' AND (waiting OR (held_since IS NOT NULL AND next_attempt_at > now()))
				THEN '` + QueueHeld + `' ELSE state END AS state,
			state AS stored, created_at, held_since,
			least(greatest(next_attempt_at, coalesce(after_done_at, next_attempt_at)), now()) AS due_at
		FROM unfinished
	)
	SELECT 'inbox', state, count(*), extract(epoch FROM now() - min(received_at))::float8
	FROM inbox WHERE state <> 'done' GROUP BY state
	UNION ALL
	SELECT 'actions', state, count(*), extract(epoch FROM now() - min(CASE
			WHEN state = '` + QueueHeld + `' THEN coalesce(held_since, created_at)
			WHEN stored = 'pending' THEN due_at
			ELSE created_at END))::float8
	FROM classified GROUP BY state
	ORDER BY 1, 2`

// ExpireLeases releases the leases of crashed or stalled workers: an
// inbox row returns to its queue, and a running action becomes ambiguous
// (its write may have been sent), so it is recovered before a retry.
func (s *Store) ExpireLeases(ctx context.Context) (inbox, actions int64, err error) {
	tag, err := s.pool.Exec(ctx, `UPDATE inbox SET `+releaseLease+`
		WHERE state = 'pending' AND lease_until < now()`)
	if err != nil {
		return 0, 0, err
	}
	inbox = tag.RowsAffected()
	tag, err = s.pool.Exec(ctx, `UPDATE actions SET state = 'ambiguous',
		last_error = 'lease expired while running', `+releaseLease+`
		WHERE state = 'running' AND lease_until < now()`)
	if err != nil {
		return inbox, 0, err
	}
	return inbox, tag.RowsAffected(), nil
}

// PruneBodies drops the stored bodies of rows finished more than
// retention ago; the row, its keys and its decision stay, so a redelivery
// is still a duplicate. Bodies hold comment text, so they do not linger.
func (s *Store) PruneBodies(ctx context.Context, retention time.Duration) (int64, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE inbox SET body = NULL
		WHERE state <> 'pending' AND body IS NOT NULL
		  AND finished_at < now() - make_interval(secs => $1)`, retention.Seconds())
	return tag.RowsAffected(), err
}
