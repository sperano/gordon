package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
)

// SetResources sets the cores and memory choices of the Vikunja task
// vikunjaID's row to r ("" for none, NULL) for the set-resources action
// keyed key on target, holding target's lock (WithTargetLock's). It
// returns superseded, writing nothing, when a set-resources of target
// queued after this one is still to run or was made (neither
// dead-lettered nor cancelled): that one carries the owner's later
// choice, whichever takes the lock first. A task without a row has
// nothing to write.
func (s *Store) SetResources(ctx context.Context, target, key string, vikunjaID int64,
	r route.Resources) (superseded bool, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := targetLock(ctx, tx, target); err != nil {
			return err
		}
		if superseded, err = laterAction(ctx, tx, action.SetResources, target, key); err != nil || superseded {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tasks SET cores = NULLIF($2, ''), memory = NULLIF($3, ''), updated_at = now()
			WHERE vikunja_id = $1 AND (cores IS DISTINCT FROM NULLIF($2, '') OR memory IS DISTINCT FROM NULLIF($3, ''))`,
			vikunjaID, r.Cores, r.Memory); err != nil {
			return fmt.Errorf("set resources of task %d: %w", vikunjaID, err)
		}
		return nil
	})
	return superseded, err
}
