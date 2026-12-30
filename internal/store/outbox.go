package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
)

// Action states.
const (
	ActionPending   = "pending"
	ActionRunning   = "running"
	ActionAmbiguous = "ambiguous"
	ActionDone      = "done"
	ActionFailed    = "failed"
)

// ClaimedAction is a leased outbox row.
type ClaimedAction struct {
	Lease
	Action  action.Action
	Family  string
	Project string
	// Scope is the inbox row's scope (event.Scope), the key the
	// per-project limit shares with the inbox processor.
	Scope   string
	InboxID int64
	// Attempts counts claims, this one included.
	Attempts int
	// Recover is set when an earlier attempt may have reached the
	// provider: it ended ambiguous, or its worker lost the lease while
	// running. The executor must look for the write's external marker
	// before writing again.
	Recover   bool
	CreatedAt time.Time
	// LastError is the row's last error before this claim, "" for none:
	// the reason of its previous deferral, or the error that left it to
	// retry, ambiguous or with its lease expired.
	LastError string
	// Waited is how long the action was due before this claim: since
	// its queueing, the end of its backoff or deferral, or its lease's
	// expiry, by the database's clock. An action whose after_key held
	// it back counts that wait too.
	Waited time.Duration
}

// ClaimActions leases up to limit due actions to owner for ttl: pending
// or ambiguous rows past their backoff, and running rows whose lease
// expired (a worker died mid-write). A pending row with an after_key also
// waits until the action it names is done; one finished as cancelled
// does not count.
func (s *Store) ClaimActions(ctx context.Context, owner string, limit int, ttl time.Duration) ([]ClaimedAction, error) {
	return s.ClaimActionsExcept(ctx, owner, limit, ttl, nil)
}

// ClaimActionsExcept is ClaimActions leaving rows of the skipped kinds
// where they are, so a worker that could not perform them now (their
// budget is full) claims what it can perform instead of deferring them.
func (s *Store) ClaimActionsExcept(ctx context.Context, owner string, limit int, ttl time.Duration,
	skip []action.Kind) ([]ClaimedAction, error) {
	kinds := make([]string, 0, len(skip))
	for _, k := range skip {
		kinds = append(kinds, string(k))
	}
	rows, err := s.pool.Query(ctx, `WITH due AS (
			SELECT id, state, last_error,
				CASE WHEN state = 'running' THEN lease_until ELSE next_attempt_at END AS due_at
			FROM actions a
			WHERE ((state IN ('pending', 'ambiguous') AND next_attempt_at <= now())
			   OR (state = 'running' AND lease_until < now()))
			  AND (after_key = '' OR state <> 'pending' OR EXISTS (SELECT 1 FROM actions d
				WHERE d.inbox_id = a.inbox_id AND d.key = a.after_key AND d.state = 'done'
				  AND d.last_error NOT LIKE '`+cancelledPrefix+`%'))
			  AND a.kind <> ALL($4::text[])
			ORDER BY next_attempt_at, id LIMIT $1
			FOR UPDATE SKIP LOCKED)
		UPDATE actions a SET state = 'running', attempts = a.attempts + 1,
			lease_token = gen_random_uuid(), lease_owner = $2,
			lease_until = now() + make_interval(secs => $3)
		FROM due WHERE a.id = due.id
		RETURNING a.id, a.lease_token::text, a.key, a.kind, a.target, a.value, a.detail, a.after_key,
			a.family, a.project,
			coalesce((SELECT i.scope FROM inbox i WHERE i.id = a.inbox_id), ''), a.inbox_id, a.attempts, due.state <> 'pending', a.created_at, due.last_error,
			greatest(extract(epoch FROM clock_timestamp() - due.due_at), 0)::float8`,
		limit, owner, ttl.Seconds(), kinds)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ClaimedAction, error) {
		var c ClaimedAction
		var kind, target string
		var waited float64
		err := r.Scan(&c.ID, &c.Token, &c.Action.Key, &kind, &target, &c.Action.Value, &c.Action.Detail, &c.Action.After,
			&c.Family, &c.Project, &c.Scope, &c.InboxID, &c.Attempts, &c.Recover, &c.CreatedAt, &c.LastError, &waited)
		c.Action.Kind, c.Action.Target = action.Kind(kind), action.Target(target)
		c.Waited = time.Duration(waited * float64(time.Second))
		return c, err
	})
}

const releaseLease = `lease_token = NULL, lease_owner = NULL, lease_until = NULL`

// ActionDone records the write as made (or found already made); a
// create-task's or a cancel-image-build's command is noted NoteCreated.
func (s *Store) ActionDone(ctx context.Context, l Lease) error {
	return s.finishAction(ctx, actionEnd{note: NoteCreated}, `UPDATE actions SET state = 'done', finished_at = now(),
		last_error = '', `+releaseLease+` WHERE id = $1 AND lease_token = $2::uuid AND state = 'running'
		RETURNING inbox_id, kind, value`, l.ID, l.Token)
}

// ActionCancelled records the action finished without being made: its
// run was stopped meanwhile. Its last error starts with the cancelled
// prefix, as a run cancelled before its submission was claimed
// (CancelRuns), so the action's dependents are cancelled too. An agent
// subtask it was to create is failed (failUncreated).
func (s *Store) ActionCancelled(ctx context.Context, l Lease, reason string) error {
	return s.finishAction(ctx, actionEnd{failure: reason}, `UPDATE actions SET state = 'done', finished_at = now(),
		last_error = '`+cancelledPrefix+`' || $3, `+releaseLease+`
		WHERE id = $1 AND lease_token = $2::uuid AND state = 'running' RETURNING inbox_id, kind, value`,
		l.ID, l.Token, reason)
}

// ActionRetry queues the action again after delay. ambiguous records
// that the write may have happened, so the next attempt recovers first.
// A limit hold it was under is over (held_since cleared).
func (s *Store) ActionRetry(ctx context.Context, l Lease, ambiguous bool, delay time.Duration, reason string) error {
	state := ActionPending
	if ambiguous {
		state = ActionAmbiguous
	}
	return execFenced(ctx, s.pool, `UPDATE actions SET state = $3, last_error = $4,
		next_attempt_at = now() + make_interval(secs => $5), held_since = NULL, `+releaseLease+`
		WHERE id = $1 AND lease_token = $2::uuid AND state = 'running'`,
		l.ID, l.Token, state, reason, delay.Seconds())
}

// ActionDefer returns the action unattempted (no executor yet, or a
// limit was full): due after delay, its state and attempts unchanged.
// limit names the limit that held it back ("" for none, as a missing
// executor): its first deferral under a limit starts the hold
// (held_since, kept by the next ones), which QueueStats reports apart
// from the backlog; a deferral under no limit ends it.
func (s *Store) ActionDefer(ctx context.Context, l Lease, recover bool, delay time.Duration, limit, reason string) error {
	state := ActionPending
	if recover {
		state = ActionAmbiguous
	}
	return execFenced(ctx, s.pool, `UPDATE actions SET state = $3, last_error = $4,
		attempts = greatest(attempts - 1, 0), next_attempt_at = now() + make_interval(secs => $5),
		held_since = CASE WHEN $6::text = '' THEN NULL ELSE coalesce(held_since, now()) END, `+releaseLease+`
		WHERE id = $1 AND lease_token = $2::uuid AND state = 'running'`,
		l.ID, l.Token, state, reason, delay.Seconds(), limit)
}

// cancelledPrefix starts the last_error of an action finished without
// being made: its run was stopped, or the action it waited for was
// dead-lettered or cancelled. Such an action is done, never retried.
const cancelledPrefix = "cancelled: "

// CancelOrphans cancels the pending actions whose prerequisite was
// dead-lettered or cancelled, level by level (each in its transaction,
// with the agent subtasks the cancelled ones were to create failed:
// failUncreated), and returns how many.
func (s *Store) CancelOrphans(ctx context.Context) (int64, error) {
	var total int64
	for {
		n, err := s.cancelOrphanLevel(ctx)
		if err != nil || n == 0 {
			return total, err
		}
		total += n
	}
}

// orphanFailure is why an agent subtask whose create-task action was
// cancelled behind a dead-lettered one could not be created.
const orphanFailure = "an earlier subtask of its batch could not be created"

// cancelOrphanLevel cancels one level of orphans and returns how many.
func (s *Store) cancelOrphanLevel(ctx context.Context) (int64, error) {
	var n int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE actions a SET state = 'done', finished_at = now(),
				last_error = '`+cancelledPrefix+`waited for ' || a.after_key
			WHERE a.state = 'pending' AND a.after_key <> '' AND EXISTS (SELECT 1 FROM actions d
				WHERE d.inbox_id = a.inbox_id AND d.key = a.after_key
				  AND (d.state = 'failed' OR (d.state = 'done' AND d.last_error LIKE '`+cancelledPrefix+`%')))
			RETURNING a.inbox_id, a.kind, a.value`)
		if err != nil {
			return err
		}
		cancelled, err := pgx.CollectRows(rows, pgx.RowToStructByPos[unmade])
		if err != nil {
			return err
		}
		n = int64(len(cancelled))
		for _, u := range cancelled {
			if err := orphanNote(ctx, tx, u); err != nil {
				return err
			}
			if err := failUncreated(ctx, tx, u.Kind, u.Value, orphanFailure); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

// ActionFailed dead-letters the action; a create-task's or a
// cancel-image-build's command is noted NoteFailed and reason, and the agent subtask it was to create is failed
// with reason (failUncreated), and an ask task the last ask under way on
// which failed waits on the owner (settleFailedAsk), and an ask's or a
// chat's draft and an ask's delivery are deleted (deleteFailedAskDraft,
// deleteFailedAskDelivery), in the same transaction.
func (s *Store) ActionFailed(ctx context.Context, l Lease, reason string) error {
	return s.finishAction(ctx, actionEnd{note: NoteFailed + " " + reason, failure: reason, askFailed: true,
		failedID: l.ID},
		`UPDATE actions SET state = 'failed', finished_at = now(), last_error = $3, `+releaseLease+
			` WHERE id = $1 AND lease_token = $2::uuid AND state = 'running' RETURNING inbox_id, kind, value`,
		l.ID, l.Token, reason)
}
