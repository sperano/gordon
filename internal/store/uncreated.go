package store

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
)

// maxFailureLength bounds, in bytes, the reason a failed agent subtask
// records: the dead-lettered action's last error, scrubbed by the
// outbox, which the wake's results quote to the agent.
const maxFailureLength = 300

// failureUnknown is the reason recorded when the action left none.
const failureUnknown = "its create-task action failed"

// unmade is an ended action: its command's inbox row, kind and value.
type unmade struct {
	InboxID int64
	Kind    string
	Value   string
}

// actionEnd is what an action's end writes besides the action: note, a
// create-task's command row's outcome note ("" for none), and failure,
// why the agent subtask a create-task was to create could not be ("" to
// leave it), and askFailed, that the action was dead-lettered, which
// settles an ask-session action's ask task (settleFailedAsk), and
// failedID, when not zero, the id of that action, whose ask's draft and
// delivery go (deleteFailedAskDraft, deleteFailedAskDelivery).
type actionEnd struct {
	note      string
	failure   string
	askFailed bool
	failedID  int64
}

// notedActions are the kinds whose end notes their command's inbox row
// (CommandStatus), as the web app reads a command with no transcript
// entry: a create-task, a cancel-image-build.
var notedActions = "'" + string(action.CreateTask) + "', '" + string(action.CancelImageBuild) + "'"

// finishAction runs finish, the fenced UPDATE of a leased action
// (RETURNING inbox_id, kind, value), and in the same transaction what its
// end means: for a create-task or a cancel-image-build (notedActions),
// end.note on its command's inbox row (the same statement) and the agent subtask it was to create failed with
// end.failure (failUncreated), and, for end.askFailed, the ask task it
// held settled (settleFailedAsk). When finish updates nothing (a stale
// lease) it returns ErrLeaseLost and writes nothing else.
func (s *Store) finishAction(ctx context.Context, end actionEnd, finish string, args ...any) error {
	n := strconv.Itoa(len(args) + 1)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var u unmade
		err := tx.QueryRow(ctx, `WITH a AS (`+finish+`),
			noted AS (UPDATE inbox i SET last_error = $`+n+`::text FROM a
				WHERE i.id = a.inbox_id AND a.kind IN (`+notedActions+`) AND $`+n+`::text <> '')
			SELECT inbox_id, kind, value FROM a`, append(args, end.note)...).Scan(&u.InboxID, &u.Kind, &u.Value)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrLeaseLost
		case err != nil:
			return err
		}
		if end.askFailed {
			if err := settleFailedAsk(ctx, tx, u); err != nil {
				return err
			}
		}
		if end.failedID != 0 {
			if err := deleteFailedAskDraft(ctx, tx, end.failedID); err != nil {
				return err
			}
			if err := deleteFailedAskDelivery(ctx, tx, end.failedID); err != nil {
				return err
			}
		}
		if end.failure == "" {
			return nil
		}
		return failUncreated(ctx, tx, u.Kind, u.Value, end.failure)
	})
}

// orphanNote is the note a create-task cancelled behind a dead-lettered
// one leaves on its command's row, unless the row is noted failed
// already: a batch's creates share their command's row, whose note then
// keeps the first failure's reason.
func orphanNote(ctx context.Context, tx pgx.Tx, u unmade) error {
	if action.Kind(u.Kind) != action.CreateTask {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE inbox SET last_error = $2 WHERE id = $1 AND last_error NOT LIKE $3`,
		u.InboxID, NoteFailed+" "+orphanFailure, NoteFailed+" %")
	return err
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
