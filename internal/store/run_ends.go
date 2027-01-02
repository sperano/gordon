package store

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// RunView is the current generation of a task's run, with how it ended
// once the observer saw it finish.
type RunView struct {
	Name    string
	Family  string
	Variant string
	// Project is the project it was submitted in, "" when unknown.
	Project string
	// Account is the subscription account it ran on, "" for none.
	Account    string
	State      string
	Phase      string
	Generation int
	CreatedAt  time.Time
	UpdatedAt  time.Time
	// End is the generation's completion record; nil before the observer
	// saw it finish (or for a run whose Task was gone before).
	End *RunEnd
}

// RunEnd is how a run generation ended: its Task's phase and status
// message, the agent's final answer (its tail), when the Task was created
// and completed (nil when unknown), the head it ran on ("" for none), and
// its last attempt's container exit code and reason, read from its
// stored stream (nil and "" without one).
type RunEnd struct {
	Phase     string
	Message   string
	Response  string
	Started   *time.Time
	Completed *time.Time
	HeadSHA   string
	ExitCode  *int
	Reason    string
}

// Duration is the time from the Task's creation to its completion; ok
// is false when either is unknown.
func (e RunEnd) Duration() (time.Duration, bool) {
	if e.Started == nil || e.Completed == nil {
		return 0, false
	}
	return e.Completed.Sub(*e.Started), true
}

// TaskRuns reads the runs of the task of Gordon id key, the most recently
// created first: the runs whose identity names it by its key (task_id)
// or by its Gordon id (gordon_task_id: the runs on its pull requests,
// which have no task_id), each with its current generation's end.
func (s *Store) TaskRuns(ctx context.Context, key int64) ([]RunView, error) {
	rows, err := s.pool.Query(ctx, `SELECT r.name, r.family, coalesce(r.identity->>'variant', ''), r.project, coalesce(r.account, ''),
			r.state, r.phase,
			r.generation, r.created_at, r.updated_at, c.name IS NOT NULL, coalesce(c.phase, ''),
			coalesce(c.message, ''), coalesce(c.response, ''), c.started_at, c.completed_at, coalesce(c.head_sha, ''),
			(a.container->>'exitCode')::int, coalesce(a.container->>'reason', '')
		FROM runs r
		LEFT JOIN run_completions c ON c.name = r.name AND c.inbox_id = r.inbox_id
		LEFT JOIN LATERAL (SELECT body->'container' AS container FROM run_attempts
			WHERE task_uid = c.task_uid AND c.task_uid <> ''
			ORDER BY body->'container'->>'finishedAt' DESC NULLS LAST, attempt_id DESC LIMIT 1) a ON true
		WHERE r.identity->>'task_id' = $1 OR r.identity->>'gordon_task_id' = $1
		ORDER BY r.created_at DESC, r.name`, strconv.FormatInt(key, 10))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanRunView)
}

// scanRunView scans a TaskRuns row.
func scanRunView(r pgx.CollectableRow) (RunView, error) {
	var v RunView
	var e RunEnd
	var ended bool
	err := r.Scan(&v.Name, &v.Family, &v.Variant, &v.Project, &v.Account, &v.State, &v.Phase, &v.Generation, &v.CreatedAt, &v.UpdatedAt,
		&ended, &e.Phase, &e.Message, &e.Response, &e.Started, &e.Completed, &e.HeadSHA, &e.ExitCode, &e.Reason)
	if ended {
		v.End = &e
	}
	return v, err
}
