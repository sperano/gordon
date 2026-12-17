package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// CompleteParent is an open task whose subtasks are all closed, and its
// project.
type CompleteParent struct {
	Task    int64
	Project string
}

// CompleteParents lists up to limit open tasks, by task key after
// after, that have
// subtasks and whose every subtask is closed (done or won't do): the
// parents a chain, or an agent's split, may close (route.Router's
// complete). An archived or deleted parent, and the global chat task, are
// left out: Gordon never writes them.
func (s *Store) CompleteParents(ctx context.Context, after int64, limit int) ([]CompleteParent, error) {
	rows, err := s.pool.Query(ctx, `SELECT p.task_key, p.project FROM tasks p
		WHERE p.task_key > $3 AND p.status <> ALL($2) AND p.archived_at IS NULL AND p.deleted_at IS NULL
			AND p.origin IS DISTINCT FROM '`+string(OriginGlobalChat)+`'
			AND EXISTS (SELECT 1 FROM task_relations r WHERE r.other_id = p.id AND r.kind = 'parent')
			AND NOT EXISTS (SELECT 1 FROM task_relations r JOIN tasks c ON c.id = r.task_id
				WHERE r.other_id = p.id AND r.kind = 'parent' AND c.status <> ALL($2))
		ORDER BY p.task_key LIMIT $1`, limit, closedStatuses, after)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (CompleteParent, error) {
		var p CompleteParent
		err := r.Scan(&p.Task, &p.Project)
		return p, err
	})
}
