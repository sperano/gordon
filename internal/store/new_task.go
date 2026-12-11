package store

import (
	"context"
	"fmt"
)

// StampNewTask writes the row of a task Gordon just created in Vikunja
// (a create-task action), with the typed fields Vikunja cannot carry:
// its effort ("" is the agent's own, whatever the project's default),
// resource choices and an ask mode. A row the task sync inserted first takes them; its status
// stays. The sync then keeps both (upsertTasks), and reads the rest
// (title, agent, flags, relations) from Vikunja as for any task. A new
// row's fix-suggestions flag is its project's setting
// (DefaultFixSuggestions without settings), as the sync's. Its
// description (the HTML the create-task sent Vikunja) fills the row's
// while it has none, as the sync's would.
func (s *Store) StampNewTask(ctx context.Context, r TaskRow) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO tasks
			(vikunja_id, project, title, status, mode, agent, effort, cores, memory,
				flag_local, flag_manual_steps, flag_fix_suggestions, description)
		SELECT $1, $2, $3, 'backlog', $4, nullif($5, ''), nullif($6, ''), nullif($7, ''), nullif($8, ''), $9, $10,
			coalesce((SELECT fix_suggestions FROM project_settings WHERE project = $2), $11), $12
		ON CONFLICT (vikunja_id) DO UPDATE SET mode = EXCLUDED.mode, agent = coalesce(EXCLUDED.agent, tasks.agent),
			effort = EXCLUDED.effort, cores = EXCLUDED.cores, memory = EXCLUDED.memory,
			description = coalesce(tasks.description, EXCLUDED.description),
			updated_at = now()
		WHERE (tasks.mode, tasks.agent, tasks.effort, tasks.cores, tasks.memory, tasks.description)
			IS DISTINCT FROM (EXCLUDED.mode, coalesce(EXCLUDED.agent, tasks.agent), EXCLUDED.effort,
				EXCLUDED.cores, EXCLUDED.memory, coalesce(tasks.description, EXCLUDED.description))`,
		r.VikunjaID, r.Project, r.Title, string(r.Mode), r.Agent, r.Effort, r.Cores, r.Memory, r.Local, r.ManualSteps,
		DefaultFixSuggestions, r.Description)
	if err != nil {
		return fmt.Errorf("stamping new task %d: %w", r.VikunjaID, err)
	}
	return nil
}
