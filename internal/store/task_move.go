package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/run"
)

// WithMoveTask runs move holding target's lock (WithTargetLock's) for
// the move-task action keyed key, then sets the project of the
// task taskID's row to project on the lock's own transaction (a task
// without a row has nothing to write). It returns superseded, without
// calling move, when
// a move-task of target queued after this one is still to run or was
// made: that one carries the later choice, whichever takes the lock
// first.
func (s *Store) WithMoveTask(ctx context.Context, target, key string, taskID int64, project string,
	move func(context.Context) error) (superseded bool, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := targetLock(ctx, tx, target); err != nil {
			return err
		}
		if superseded, err = laterAction(ctx, tx, action.MoveTask, target, key); err != nil || superseded {
			return err
		}
		if err := move(ctx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tasks SET project = $2, updated_at = now()
			WHERE id = $1 AND project <> $2`, taskID, project); err != nil {
			return fmt.Errorf("set project of task %d: %w", taskID, err)
		}
		if err := lockTaskRow(ctx, tx, taskID); err != nil {
			return err
		}
		return replanMoved(ctx, tx, taskID, key)
	})
	return superseded, err
}

// TaskProject reads the project of the task taskID's row;
// ErrNoTaskRow when it has no row.
func (s *Store) TaskProject(ctx context.Context, taskID int64) (string, error) {
	var project string
	err := s.pool.QueryRow(ctx, `SELECT project FROM tasks WHERE id = $1`, taskID).Scan(&project)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNoTaskRow
	}
	return project, err
}

// LiveTaskRuns names, in name order, the runs of the task taskID in a
// task family (run.TaskFamilies: its implementation, follow-up, wake
// and alert triage runs) that have not finished: those a move-task waits for.
func (s *Store) LiveTaskRuns(ctx context.Context, taskID int64) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT name FROM runs
		WHERE identity->>'task_id' = $1 AND family = ANY($2) AND state <> $3 ORDER BY name`,
		strconv.FormatInt(taskID, 10), familyNames(run.TaskFamilies), runFinished)
	if err != nil {
		return nil, fmt.Errorf("live runs of task %d: %w", taskID, err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
