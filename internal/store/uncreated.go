package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
)

// maxFailureLength bounds, in bytes, the reason a failed agent subtask
// records: the dead-lettered action's last error, scrubbed by the
// outbox, which the wake's results quote to the agent.
const maxFailureLength = 300

// failureUnknown is the reason recorded when the action left none.
const failureUnknown = "its create-task action failed"

// unmade is an action ended without its write: its kind and value.
type unmade struct {
	Kind  string
	Value string
}

// finishUnmade runs update, a fenced update ending a leased action
// without its write (RETURNING kind, value; ErrLeaseLost when it ends
// none), and fails the agent subtask a create-task was to create, in one
// transaction: the dead-letter and the settled subtask commit together.
func (s *Store) finishUnmade(ctx context.Context, reason, update string, args ...any) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var u unmade
		err := tx.QueryRow(ctx, update, args...).Scan(&u.Kind, &u.Value)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrLeaseLost
		case err != nil:
			return err
		}
		return failUncreated(ctx, tx, u.Kind, u.Value, reason)
	})
}

// failUncreated settles as failed the agent subtask whose create-task
// action (kind, its proposal's key: the action's value) ended without
// creating it: dead-lettered, or cancelled behind one that was (the
// actions of a batch are chained, so every later one is cancelled too).
// A proposal already linked to a task, or rejected, is left as it is.
// The parent's pending wake is tried in the same transaction: a failed
// subtask is settled (route.OutcomeNotCreated), and so are the siblings
// blocked by it.
func failUncreated(ctx context.Context, tx pgx.Tx, kind, key, reason string) error {
	if action.Kind(kind) != action.CreateTask || key == "" {
		return nil
	}
	var parent int64
	err := tx.QueryRow(ctx, `UPDATE agent_subtasks SET state = 'failed', failure = $2
		WHERE key = $1 AND subtask IS NULL AND state IN ('proposed', 'approved') RETURNING parent`,
		key, failureText(reason)).Scan(&parent)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return err
	}
	_, err = fireParentWake(ctx, tx, parent)
	return err
}

// failureText is reason cut to maxFailureLength (on a rune boundary), or
// failureUnknown for none.
func failureText(reason string) string {
	if reason == "" {
		return failureUnknown
	}
	if len(reason) <= maxFailureLength {
		return reason
	}
	cut := 0
	for i := range reason {
		if i > maxFailureLength {
			break
		}
		cut = i
	}
	return reason[:cut]
}
