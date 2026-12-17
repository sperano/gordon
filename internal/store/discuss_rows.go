package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// retireDiscussStatements are the rewrites of
// 202612170659_drop_discuss_mode.sql, which each worker start repeats:
// the mode checks still admit discuss for the pods of the previous
// release, so a discuss row one of them wrote after the migration is
// turned into do here. A task or a project default in discuss becomes
// do; a discuss subtask becomes do, and an approved one not started yet
// (no task row, or its row in the backlog or queued) goes back to
// proposed with its decision cleared, for the owner's go as do: they
// approved a read-only run, not the implementation run it would now get.
var retireDiscussStatements = []string{
	`UPDATE tasks SET mode = 'do', updated_at = now() WHERE mode = 'discuss'`,
	`UPDATE agent_subtasks a SET mode = 'do',
		state = CASE WHEN u.unstarted THEN 'proposed' ELSE a.state END,
		decided_by = CASE WHEN u.unstarted THEN '' ELSE a.decided_by END,
		decided_at = CASE WHEN u.unstarted THEN NULL ELSE a.decided_at END
		FROM (SELECT id, state = 'approved' AND NOT EXISTS (SELECT 1 FROM tasks t
				WHERE t.task_key = s.subtask AND t.status NOT IN ('backlog', 'queued')) AS unstarted
			FROM agent_subtasks s WHERE mode = 'discuss') u
		WHERE a.id = u.id`,
	`UPDATE project_settings SET default_mode = 'do', updated_at = now() WHERE default_mode = 'discuss'`,
}

// RetireDiscussRows turns the rows still in the removed discuss mode
// (tasks, agent subtasks, project defaults) into do, in one transaction,
// as 202612170659_drop_discuss_mode.sql did (retireDiscussStatements),
// and reports how many rows it rewrote.
func (s *Store) RetireDiscussRows(ctx context.Context) (int, error) {
	rewritten := 0
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, stmt := range retireDiscussStatements {
			tag, err := tx.Exec(ctx, stmt)
			if err != nil {
				return err
			}
			rewritten += int(tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("retiring discuss rows: %w", err)
	}
	return rewritten, nil
}
