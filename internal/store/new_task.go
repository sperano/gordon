package store

import (
	"context"
	"fmt"
)

// StampNewTask writes the row of a task Gordon just created in Vikunja
// (a create-task action), with the typed fields Vikunja cannot carry:
// its effort ("" is the agent's own, whatever the project's default) and
// an ask mode. A row the task sync inserted first takes them; its status
// stays. The sync then keeps both (upsertTasks), and reads the rest
// (title, agent, flags, relations) from Vikunja as for any task.
func (s *Store) StampNewTask(ctx context.Context, r TaskRow) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO tasks
			(vikunja_id, project, title, status, mode, agent, effort, flag_local, flag_manual_steps)
		VALUES ($1, $2, $3, 'backlog', $4, nullif($5, ''), nullif($6, ''), $7, $8)
		ON CONFLICT (vikunja_id) DO UPDATE SET mode = EXCLUDED.mode, agent = coalesce(EXCLUDED.agent, tasks.agent),
			effort = EXCLUDED.effort, updated_at = now()
		WHERE (tasks.mode, tasks.agent, tasks.effort)
			IS DISTINCT FROM (EXCLUDED.mode, coalesce(EXCLUDED.agent, tasks.agent), EXCLUDED.effort)`,
		r.VikunjaID, r.Project, r.Title, string(r.Mode), r.Agent, r.Effort, r.Local, r.ManualSteps)
	if err != nil {
		return fmt.Errorf("stamping new task %d: %w", r.VikunjaID, err)
	}
	return nil
}
