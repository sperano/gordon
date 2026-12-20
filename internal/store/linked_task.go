package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/route"
)

// DefaultFixSuggestions is the fix-suggestions flag of a task whose
// project has no settings row: on, as every implementation run used to
// open its pull request with the fix-suggestions label.
const DefaultFixSuggestions = true

// ErrNoTaskRow is a write to the row of a task the task sync has not
// created yet.
var ErrNoTaskRow = errors.New("task has no row yet")

// LinkedTask is what a run on a pull request takes from the task the
// pull request is linked to and from its project, instead of the pull
// request's labels.
type LinkedTask struct {
	// Project is the task row's project: "" when there is no task or no
	// row yet. A row of a project the pull request's repository does not
	// serve is no link the caller may take anything from.
	Project string
	// Agent is the task row's agent: "" when there is no task, no row
	// yet, or a row naming none.
	Agent string
	// DefaultAgent is the project's default agent: "" when the project
	// has no settings row.
	DefaultAgent string
	// FixSuggestions is the task row's fix-suggestions flag; without a
	// row the project's setting, DefaultFixSuggestions without settings.
	FixSuggestions bool
	// Resources are the task row's cores, memory and account choices: none when
	// there is no task, no row yet, or a row without a choice.
	Resources route.Resources
}

// LinkedTask reads, in one query, the row of the task of ledger key
// taskID (0: the pull request is linked to none) and the settings of project.
// A missing row or settings row is no error: its fields are empty, or
// the defaults.
func (s *Store) LinkedTask(ctx context.Context, taskID int64, project string) (LinkedTask, error) {
	var t LinkedTask
	err := s.pool.QueryRow(ctx, `SELECT
			coalesce((SELECT project FROM tasks WHERE task_key = $1), ''),
			coalesce((SELECT agent FROM tasks WHERE task_key = $1), ''),
			coalesce((SELECT default_agent FROM project_settings WHERE project = $2), ''),
			coalesce((SELECT flag_fix_suggestions FROM tasks WHERE task_key = $1),
				(SELECT fix_suggestions FROM project_settings WHERE project = $2), $3),
			coalesce((SELECT cores FROM tasks WHERE task_key = $1), ''),
			coalesce((SELECT memory FROM tasks WHERE task_key = $1), ''),
			coalesce((SELECT account FROM tasks WHERE task_key = $1), '')`,
		taskID, project, DefaultFixSuggestions).Scan(&t.Project, &t.Agent, &t.DefaultAgent, &t.FixSuggestions,
		&t.Resources.Cores, &t.Resources.Memory, &t.Resources.Account)
	return t, err
}

// TaskResources reads the cores, memory and account choices of the row
// of the task keyed taskID (its task key): none when it has no row or the
// row no choice.
func (s *Store) TaskResources(ctx context.Context, taskID int64) (route.Resources, error) {
	var r route.Resources
	err := s.pool.QueryRow(ctx, `SELECT coalesce(cores, ''), coalesce(memory, ''), coalesce(account, '')
		FROM tasks WHERE task_key = $1`, taskID).Scan(&r.Cores, &r.Memory, &r.Account)
	if errors.Is(err, pgx.ErrNoRows) {
		return route.Resources{}, nil
	}
	return r, err
}

// SetFixSuggestions sets the fix-suggestions flag of the task
// taskID's row to on (the owner's set-fix-suggestions command); a
// flag already so is left as it is. ErrNoTaskRow when the task has no
// row.
func (s *Store) SetFixSuggestions(ctx context.Context, taskID int64, on bool) error {
	var exists bool
	err := s.pool.QueryRow(ctx, `WITH set AS (
			UPDATE tasks SET flag_fix_suggestions = $2, updated_at = now()
			WHERE task_key = $1 AND flag_fix_suggestions <> $2
		)
		SELECT EXISTS (SELECT 1 FROM tasks WHERE task_key = $1)`, taskID, on).Scan(&exists)
	switch {
	case err != nil:
		return err
	case !exists:
		return ErrNoTaskRow
	}
	return nil
}

// FixSuggestions reads the fix-suggestions flag of the task
// taskID's row; ErrNoTaskRow when it has no row.
func (s *Store) FixSuggestions(ctx context.Context, taskID int64) (bool, error) {
	var on bool
	err := s.pool.QueryRow(ctx, `SELECT flag_fix_suggestions FROM tasks WHERE task_key = $1`,
		taskID).Scan(&on)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNoTaskRow
	}
	return on, err
}
