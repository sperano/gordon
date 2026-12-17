package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
)

// SetTaskMode sets the mode and ops target ("" for none) of the task
// taskKey's row (the owner's set-mode command), holding target's lock
// for the set-mode action keyed key. It returns superseded, writing
// nothing, when a set-mode of target queued after this one is still to
// run or was made: that one carries the owner's later choice (as
// SetResources). A task without a row has nothing to write.
func (s *Store) SetTaskMode(ctx context.Context, target, key string, taskKey int64, mode TaskMode,
	opsTarget string) (superseded bool, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := targetLock(ctx, tx, target); err != nil {
			return err
		}
		if superseded, err = laterAction(ctx, tx, action.SetMode, target, key); err != nil || superseded {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tasks SET mode = $2, ops_target = nullif($3, ''), updated_at = now()
			WHERE task_key = $1 AND (mode <> $2 OR ops_target IS DISTINCT FROM nullif($3, ''))`,
			taskKey, string(mode), opsTarget); err != nil {
			return fmt.Errorf("set mode of task %d: %w", taskKey, err)
		}
		return nil
	})
	return superseded, err
}

// TaskModeOf reads the mode and ops target ("" for none) of the task
// taskKey's row; ErrNoTaskRow when it has none.
func (s *Store) TaskModeOf(ctx context.Context, taskKey int64) (TaskMode, string, error) {
	var mode, opsTarget string
	err := s.pool.QueryRow(ctx, `SELECT mode, coalesce(ops_target, '') FROM tasks WHERE task_key = $1`,
		taskKey).Scan(&mode, &opsTarget)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNoTaskRow
	}
	return TaskMode(mode), opsTarget, err
}
