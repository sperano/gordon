package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// TitleEditDetail is the detail of the transcript entry the owner's title
// edit records (a command entry, its body the new title): migration
// 202612282138_task_title_edits's trigger writes it.
const TitleEditDetail = "edit-title"

// EditTaskTitle sets the title of Gordon task id to title, as by (the
// owner in the web app) wrote it, unless it already is exactly that; the
// task's transcript records the edit (migration
// 202612282138_task_title_edits's trigger). It reports whether the title
// changed; ErrNoTask when there is no such task, ErrTaskArchived for an
// archived one. As EditTaskDescription does, the update re-checks
// archived_at on the row it locks, so a task archived while the statement
// waits for the lock is left as it is (reported unchanged).
func (s *Store) EditTaskTitle(ctx context.Context, id int64, title, by string) (bool, error) {
	var archived, changed bool
	err := s.pool.QueryRow(ctx, `WITH t AS (SELECT id, archived_at IS NOT NULL AS archived FROM tasks WHERE id = $1),
		u AS (UPDATE tasks SET title = $2, title_edited_at = now(), title_edited_by = $3, updated_at = now()
			FROM t WHERE tasks.id = t.id AND NOT t.archived AND tasks.archived_at IS NULL
				AND tasks.title IS DISTINCT FROM $2
			RETURNING tasks.id)
		SELECT t.archived, EXISTS (SELECT 1 FROM u) FROM t`,
		id, title, by).Scan(&archived, &changed)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, ErrNoTask
	case err != nil:
		return false, fmt.Errorf("editing task %d's title: %w", id, err)
	case archived:
		return false, ErrTaskArchived
	}
	return changed, nil
}
