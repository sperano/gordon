package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
)

// WithMoveTask runs move holding target's lock (WithTargetLock's) for
// the move-task action keyed key, then sets the project of the Vikunja
// task vikunjaID's row to project on the lock's own transaction (a task
// without a row has nothing to write: the task sync derives it from the
// moved Vikunja task), once no task sync pass runs: a pass that listed
// the task before the move would otherwise write its old project over
// the new one. It returns superseded, without calling move, when
// a move-task of target queued after this one is still to run or was
// made: that one carries the later choice, whichever takes the lock
// first.
func (s *Store) WithMoveTask(ctx context.Context, target, key string, vikunjaID int64, project string,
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
		// The pass takes no target lock, so waiting here holding this one
		// cannot deadlock it.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", taskPassLockKey); err != nil {
			return fmt.Errorf("task sync pass lock: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE tasks SET project = $2, updated_at = now()
			WHERE vikunja_id = $1 AND project <> $2`, vikunjaID, project); err != nil {
			return fmt.Errorf("set project of task %d: %w", vikunjaID, err)
		}
		return nil
	})
	return superseded, err
}

// TaskProject reads the project of the Vikunja task vikunjaID's row;
// ErrNoTaskRow when it has no row.
func (s *Store) TaskProject(ctx context.Context, vikunjaID int64) (string, error) {
	var project string
	err := s.pool.QueryRow(ctx, `SELECT project FROM tasks WHERE vikunja_id = $1`, vikunjaID).Scan(&project)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNoTaskRow
	}
	return project, err
}
