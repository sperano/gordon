package store

import "context"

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
}

// LinkedTask reads, in one query, the row of the Vikunja task vikunjaID
// (0: the pull request is linked to none) and the settings of project.
// A missing row or settings row is no error: its fields are empty.
func (s *Store) LinkedTask(ctx context.Context, vikunjaID int64, project string) (LinkedTask, error) {
	var t LinkedTask
	err := s.pool.QueryRow(ctx, `SELECT
			coalesce((SELECT agent FROM tasks WHERE vikunja_id = $1), ''),
			coalesce((SELECT default_agent FROM project_settings WHERE project = $2), '')`,
		vikunjaID, project).Scan(&t.Agent, &t.DefaultAgent)
	return t, err
}
