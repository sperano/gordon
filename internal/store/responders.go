package store

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// Responder is a run that answers a Vikunja task (run.TaskFamilies): one
// that has not finished, or one finished while its Task still exists (a
// cancelled run whose Task Kelos is still deleting, or one that ended).
type Responder struct {
	Name    string
	InboxID int64
	// Finished reports a run Gordon finished whose Task still exists: it
	// holds a new responder only while Kelos still runs that Task.
	Finished bool
	// Queued reports a run still waiting for its Task: submitting, with
	// its generation's submission still to run (pending, running or
	// ambiguous). A submitting run whose submission dead-lettered never
	// starts, so it holds nothing back.
	Queued bool
}

// TaskResponders lists the runs of Vikunja task task that answer it,
// unfinished or with their Task still existing, but the run except, the
// earliest generation first (its inbox row's id, then its name).
func (s *Store) TaskResponders(ctx context.Context, task int64, except string) ([]Responder, error) {
	return taskResponders(ctx, s.pool, task, except)
}

// SettleTaskStatus writes c, the status change a task's last responder
// ending makes, with the projection queued on generation inboxID's row,
// unless busy reports one of the task's responders still answering it.
// It locks the task's row first, in the transaction it reads the
// responders and writes the status on: a decision changing that task's
// status (applyStatus) waits for it, or it for the decision, so a run a
// decision records is seen, and a decision's status is never overwritten
// by an older view. busy runs holding the row lock.
func (s *Store) SettleTaskStatus(ctx context.Context, inboxID int64, c route.StatusChange,
	busy func(context.Context, []Responder) (bool, error)) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockTaskRow(ctx, tx, c.TaskID); err != nil {
			return err
		}
		others, err := taskResponders(ctx, tx, c.TaskID, "")
		if err != nil {
			return err
		}
		if b, err := busy(ctx, others); b || err != nil {
			return err
		}
		_, err = recordStatus(ctx, tx, inboxID, route.Decision{StatusChange: &c})
		return err
	})
}

// lockTaskRow locks Vikunja task task's row, when it has one, until tx
// ends: status changes of one task take it one at a time.
func lockTaskRow(ctx context.Context, tx pgx.Tx, task int64) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM tasks WHERE vikunja_id = $1 FOR NO KEY UPDATE`, task)
	return err
}

func taskResponders(ctx context.Context, q querier, task int64, except string) ([]Responder, error) {
	families := make([]string, len(run.TaskFamilies))
	for i, f := range run.TaskFamilies {
		families[i] = string(f)
	}
	rows, err := q.Query(ctx, `SELECT r.name, r.inbox_id, r.state = '`+runFinished+`',
			r.state = '`+runSubmitting+`' AND EXISTS (
				SELECT 1 FROM actions a WHERE a.inbox_id = r.inbox_id AND a.key = $4 || r.name
					AND a.state IN ('`+ActionPending+`', '`+ActionRunning+`', '`+ActionAmbiguous+`'))
		FROM runs r
		WHERE r.identity->>'task_id' = $1 AND r.family = ANY($2) AND r.name <> $3
			AND (r.state <> '`+runFinished+`' OR r.task_exists)
		ORDER BY r.inbox_id, r.name`, strconv.FormatInt(task, 10), families, except, submitKeyPrefix())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Responder, error) {
		var o Responder
		err := r.Scan(&o.Name, &o.InboxID, &o.Finished, &o.Queued)
		return o, err
	})
}
