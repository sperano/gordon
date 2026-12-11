package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
)

// WithSetAgent runs swap holding target's lock (WithTargetLock's) for
// the set-agent action keyed key, then sets the agent of the Vikunja
// task vikunjaID's row to agent on the lock's own transaction, so the
// write needs no second pool connection (a task without a row has
// nothing to write). It returns superseded, without calling swap, when
// a set-agent of target queued after this one is still to run or was
// made (neither dead-lettered nor cancelled): that one carries the
// owner's later choice, whichever takes the lock first.
func (s *Store) WithSetAgent(ctx context.Context, target, key string, vikunjaID int64, agent string,
	swap func(context.Context) error) (superseded bool, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := targetLock(ctx, tx, target); err != nil {
			return err
		}
		if superseded, err = laterAction(ctx, tx, action.SetAgent, target, key); err != nil || superseded {
			return err
		}
		if err := swap(ctx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tasks SET agent = $2, updated_at = now()
			WHERE vikunja_id = $1 AND agent IS DISTINCT FROM $2`, vikunjaID, agent); err != nil {
			return fmt.Errorf("set agent of task %d: %w", vikunjaID, err)
		}
		return nil
	})
	return superseded, err
}

// laterAction says whether an action of kind on target created after
// the latest one keyed key (none: an action not in the outbox, which
// nothing orders against) is pending, running, ambiguous or made.
func laterAction(ctx context.Context, tx pgx.Tx, kind action.Kind, target, key string) (bool, error) {
	var later bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM actions l
			WHERE l.kind = $3 AND l.target = $1
			  AND l.id > (SELECT max(id) FROM actions WHERE kind = $3 AND target = $1 AND key = $2)
			  AND l.state <> 'failed'
			  AND NOT (l.state = 'done' AND l.last_error LIKE '`+cancelledPrefix+`%'))`,
		target, key, string(kind)).Scan(&later)
	if err != nil {
		return false, fmt.Errorf("reading later %ss: %w", kind, err)
	}
	return later, nil
}

// TaskAgent reads the agent of the Vikunja task vikunjaID's row ("" for
// none); ErrNoTaskRow when it has no row.
func (s *Store) TaskAgent(ctx context.Context, vikunjaID int64) (string, error) {
	var agent string
	err := s.pool.QueryRow(ctx, `SELECT coalesce(agent, '') FROM tasks WHERE vikunja_id = $1`,
		vikunjaID).Scan(&agent)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNoTaskRow
	}
	return agent, err
}
