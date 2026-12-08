package store

import (
	"context"
	"fmt"
)

// RelationReaches reports whether Gordon's stored relations of kind lead
// from the Vikunja task from to the Vikunja task to: from's parent (or
// blocker), that one's, and so on, reach to. A set-relation that would
// add the edge to -> from of that kind then closes a cycle. A task
// without a row, and a related kind, reach nothing.
func (s *Store) RelationReaches(ctx context.Context, kind RelationKind, from, to int64) (bool, error) {
	var reaches bool
	err := s.pool.QueryRow(ctx, `WITH RECURSIVE reached (id) AS (
			SELECT r.other_id FROM task_relations r JOIN tasks t ON t.id = r.task_id
			WHERE t.vikunja_id = $2 AND r.kind = $1
			UNION
			SELECT r.other_id FROM task_relations r JOIN reached ON reached.id = r.task_id
			WHERE r.kind = $1
		)
		SELECT EXISTS (SELECT 1 FROM reached JOIN tasks t ON t.id = reached.id WHERE t.vikunja_id = $3)`,
		string(kind), from, to).Scan(&reaches)
	if err != nil {
		return false, fmt.Errorf("reading the relations from task %d: %w", from, err)
	}
	return reaches && kind != RelationRelated, nil
}
