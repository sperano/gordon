package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
)

// SetAccount sets the account choice of the task taskID's row to account
// ("" for none, NULL) for the set-account action keyed key on target,
// holding target's lock (WithTargetLock's). It returns superseded,
// writing nothing, when a set-account of target queued after this one is
// still to run or was made (neither dead-lettered nor cancelled): that
// one carries the owner's later choice. A task without a row has nothing
// to write.
func (s *Store) SetAccount(ctx context.Context, target, key string, taskID int64, account string) (superseded bool, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := targetLock(ctx, tx, target); err != nil {
			return err
		}
		if superseded, err = laterAction(ctx, tx, action.SetAccount, target, key); err != nil || superseded {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tasks SET account = NULLIF($2, ''), updated_at = now()
			WHERE task_key = $1 AND account IS DISTINCT FROM NULLIF($2, '')`, taskID, account); err != nil {
			return fmt.Errorf("set account of task %d: %w", taskID, err)
		}
		return nil
	})
	return superseded, err
}

// TaskAccount reads the account choice of the row of the task keyed
// taskID: "" when it has no row or the row no choice.
func (s *Store) TaskAccount(ctx context.Context, taskID int64) (string, error) {
	var account string
	err := s.pool.QueryRow(ctx, `SELECT coalesce(account, '') FROM tasks WHERE task_key = $1`, taskID).Scan(&account)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return account, err
}
