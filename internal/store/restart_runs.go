package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/route"
)

// LatestRun is the most recently created run of route.RestartFamilies
// of the task of Gordon id task: its own runs (identity task_id) and the
// runs on its pull requests (gordon_task_id, which alone names their
// task). Runs created at the same time are
// ordered by name, as the task page lists them (TaskRuns), so the page's
// Restart and the command pick the same run. A task with none has a
// LatestRun with no name. Its built Task is nil once PruneTasks dropped it.
func (s *Store) LatestRun(ctx context.Context, task int64) (route.LatestRun, error) {
	families := make([]string, len(route.RestartFamilies))
	for i, f := range route.RestartFamilies {
		families[i] = string(f)
	}
	var out route.LatestRun
	var state string
	err := s.pool.QueryRow(ctx, `SELECT name, inbox_id, state, phase, identity, profile, task FROM runs
		WHERE family = ANY($2) AND (identity->>'task_id' = $1::bigint::text
			OR identity->>'gordon_task_id' = $1::bigint::text)
		ORDER BY created_at DESC, name LIMIT 1`, task, families).
		Scan(&out.Name, &out.InboxID, &state, &out.Phase, &out.Identity, &out.Profile, &out.Task)
	if errors.Is(err, pgx.ErrNoRows) {
		return route.LatestRun{}, nil
	}
	out.Finished = state == runFinished
	return out, err
}
