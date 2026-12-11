package store

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/route"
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

// runTaskSQL selects how the runs of the Vikunja task $1 ($2, the same
// id as text) are keyed (run.TaskKey): by its row's Gordon id, keeping
// its kelos/vikunja-<id> branch when its row is marked
// vikunja_run_names or one of its runs pushed that branch already (one
// named by its Vikunja id, vik-<id>-..., by a pod older than the mark,
// or one led by its Gordon id that kept the branch). No row: none.
const runTaskSQL = `SELECT t.id, t.vikunja_run_names OR EXISTS (SELECT 1 FROM runs r
		WHERE r.identity->>'task_id' = $2 AND (r.name LIKE 'vik-%' OR r.identity->>'vikunja_branch' = 'true'))
	FROM tasks t WHERE t.vikunja_id = $1`

// runTaskKey is how the runs of Vikunja task vikunjaID are keyed
// (runTaskSQL); false when the task has no row.
func runTaskKey(ctx context.Context, q querier, vikunjaID int64) (run.TaskKey, bool, error) {
	var key run.TaskKey
	err := q.QueryRow(ctx, runTaskSQL, vikunjaID, strconv.FormatInt(vikunjaID, 10)).Scan(&key.GordonID, &key.VikunjaBranch)
	if errors.Is(err, pgx.ErrNoRows) {
		return run.TaskKey{}, false, nil
	}
	return key, err == nil, err
}

// RunTask is how the new runs of a Vikunja task are keyed
// (run.Identity.Keyed): a task without a row first gets one from seed,
// in the backlog (seedTaskSQL; the decision's status change then moves
// it), so that every run is led by a Gordon id.
func (l *Ledger) RunTask(taskID int64, seed route.TaskSeed) run.TaskKey {
	if l.Err != nil {
		return run.TaskKey{}
	}
	if _, err := l.q.Exec(l.ctx, seedTaskSQL, taskID, seed.Project, seed.Title, route.StatusBacklog,
		string(ModeOf(seed.Mode)), DefaultFixSuggestions); err != nil {
		l.Err = err
		return run.TaskKey{}
	}
	key, _, err := runTaskKey(l.ctx, l.q, taskID)
	if err != nil {
		l.Err = err
	}
	return key
}
