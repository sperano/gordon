package store

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/run"
)

// ResolveTask is the Vikunja id of the task ref names: a Vikunja ref's
// own id; for a Gordon ref, its row's Vikunja id, 0 when there is no such
// row or it has no Vikunja task.
func (s *Store) ResolveTask(ctx context.Context, ref run.TaskRef) (int64, error) {
	return resolveTask(ctx, s.pool, ref)
}

func resolveTask(ctx context.Context, q querier, ref run.TaskRef) (int64, error) {
	if !ref.Gordon {
		return ref.ID, nil
	}
	var id int64
	err := q.QueryRow(ctx, `SELECT coalesce(vikunja_id, 0) FROM tasks WHERE id = $1`, ref.ID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// runTaskSQL selects the Gordon id that names and branches the runs of
// the Vikunja task $1 ($2, the same id as text): none when the task has no row,
// its row is marked vikunja_run_names, or one of its runs was named by
// its Vikunja id already (vik-<id>-..., by a pod older than the mark).
const runTaskSQL = `SELECT t.id FROM tasks t WHERE t.vikunja_id = $1 AND NOT t.vikunja_run_names
	AND NOT EXISTS (SELECT 1 FROM runs r WHERE r.identity->>'task_id' = $2 AND r.name LIKE 'vik-%')`

// runTaskID is the Gordon id the runs of Vikunja task vikunjaID are
// named and branched by (runTaskSQL), 0 for its Vikunja id.
func runTaskID(ctx context.Context, q querier, vikunjaID int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, runTaskSQL, vikunjaID, strconv.FormatInt(vikunjaID, 10)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// RunTask is the Gordon id the runs of a Vikunja task are named and
// branched by (run.Identity.GordonTaskID), 0 when they keep its Vikunja
// id.
func (l *Ledger) RunTask(taskID int64) int64 {
	if l.Err != nil {
		return 0
	}
	id, err := runTaskID(l.ctx, l.q, taskID)
	if err != nil {
		l.Err = err
	}
	return id
}
