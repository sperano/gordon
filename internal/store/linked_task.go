package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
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
	// Agent is the task row's agent: "" when there is no task, no row
	// yet, or a row naming none.
	Agent string
	// DefaultAgent is the project's default agent: "" when the project
	// has no settings row.
	DefaultAgent string
	// FixSuggestions is the task row's fix-suggestions flag; without a
	// row the project's setting, DefaultFixSuggestions without settings.
	FixSuggestions bool
}

// LinkedTask reads, in one query, the row of the Vikunja task vikunjaID
// (0: the pull request is linked to none) and the settings of project.
// A missing row or settings row is no error: its fields are empty, or
// the defaults.
func (s *Store) LinkedTask(ctx context.Context, vikunjaID int64, project string) (LinkedTask, error) {
	var t LinkedTask
	err := s.pool.QueryRow(ctx, `SELECT
			coalesce((SELECT agent FROM tasks WHERE vikunja_id = $1), ''),
			coalesce((SELECT default_agent FROM project_settings WHERE project = $2), ''),
			coalesce((SELECT flag_fix_suggestions FROM tasks WHERE vikunja_id = $1),
				(SELECT fix_suggestions FROM project_settings WHERE project = $2), $3)`,
		vikunjaID, project, DefaultFixSuggestions).Scan(&t.Agent, &t.DefaultAgent, &t.FixSuggestions)
	return t, err
}

// ClearFixSuggestions turns the fix-suggestions flag of the Vikunja task
// vikunjaID's row off; a flag already off is left as it is. ErrNoTaskRow
// when the task has no row yet.
func (s *Store) ClearFixSuggestions(ctx context.Context, vikunjaID int64) error {
	var exists bool
	err := s.pool.QueryRow(ctx, `WITH cleared AS (
			UPDATE tasks SET flag_fix_suggestions = false, updated_at = now()
			WHERE vikunja_id = $1 AND flag_fix_suggestions
		)
		SELECT EXISTS (SELECT 1 FROM tasks WHERE vikunja_id = $1)`, vikunjaID).Scan(&exists)
	switch {
	case err != nil:
		return err
	case !exists:
		return ErrNoTaskRow
	}
	return nil
}

// FixSuggestionsCleared reports whether the fix-suggestions flag of the
// Vikunja task vikunjaID's row is off; ErrNoTaskRow when it has no row
// yet.
func (s *Store) FixSuggestionsCleared(ctx context.Context, vikunjaID int64) (bool, error) {
	var on bool
	err := s.pool.QueryRow(ctx, `SELECT flag_fix_suggestions FROM tasks WHERE vikunja_id = $1`,
		vikunjaID).Scan(&on)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNoTaskRow
	}
	return !on, err
}
