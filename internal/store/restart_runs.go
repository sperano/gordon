package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/route"
)

// LatestRun is the most recently created run of route.RestartFamilies
// of the task: its own runs by its task key, and the runs on its pull
// request by its Gordon id (gordonID, 0 when unknown: none of them),
// which alone names their task. Runs created at the same time are
// ordered by name, as the task page lists them (TaskRuns), so the page's
// Restart and the command pick the same run. A task with none has a
// LatestRun with no name. Its built Task is nil once PruneTasks dropped it.
func (s *Store) LatestRun(ctx context.Context, task, gordonID int64) (route.LatestRun, error) {
	families := make([]string, len(route.RestartFamilies))
	for i, f := range route.RestartFamilies {
		families[i] = string(f)
	}
	var out route.LatestRun
	var state string
	err := s.pool.QueryRow(ctx, `SELECT name, inbox_id, state, phase, identity, profile, task FROM runs
		WHERE family = ANY($3) AND (identity->>'task_id' = $1::bigint::text
			OR ($2 > 0 AND identity->>'gordon_task_id' = $2::bigint::text))
		ORDER BY created_at DESC, name LIMIT 1`, task, gordonID, families).
		Scan(&out.Name, &out.InboxID, &state, &out.Phase, &out.Identity, &out.Profile, &out.Task)
	if errors.Is(err, pgx.ErrNoRows) {
		return route.LatestRun{}, nil
	}
	out.Finished = state == runFinished
	return out, err
}
