package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// taskTagNames and taskTagColors are SQL arrays of task t's tags' names
// and colours, by name: taskViewColumns' last two.
const (
	taskTagNames = `ARRAY(SELECT tg_g.name FROM task_tags tg_t JOIN tags tg_g ON tg_g.name = tg_t.tag
	WHERE tg_t.task_id = t.id ORDER BY tg_g.name)`
	taskTagColors = `ARRAY(SELECT tg_g.color FROM task_tags tg_t JOIN tags tg_g ON tg_g.name = tg_t.tag
	WHERE tg_t.task_id = t.id ORDER BY tg_g.name)`
)

// taskTags pairs the names and colours taskTagNames and taskTagColors
// read; nil for none.
func taskTags(names, colors []string) []TaskTag {
	if len(names) == 0 || len(names) != len(colors) {
		return nil
	}
	out := make([]TaskTag, len(names))
	for i := range names {
		out[i] = TaskTag{Name: names[i], Color: colors[i]}
	}
	return out
}

// lockTaskForTags locks task $1's row and answers whether it is
// archived.
const lockTaskForTags = `SELECT archived_at IS NOT NULL FROM tasks WHERE id = $1 FOR UPDATE`

// createTags creates the tags of $1 that do not exist yet, the ith new
// one (by name, from 0) in colour $2[(count of tags + i) mod length]: the
// presets in turn.
const createTags = `INSERT INTO tags (name, color)
	SELECT n, ($2::text[])[1 + ((SELECT count(*) FROM tags) + row_number() OVER (ORDER BY n) - 1)
		% cardinality($2::text[])]
	FROM unnest($1::text[]) AS u(n)
	WHERE NOT EXISTS (SELECT 1 FROM tags WHERE name = n)
	ON CONFLICT (name) DO NOTHING`

// SetTaskTags replaces Gordon task id's tags with names (normalized as
// NormalizeTag does, duplicates dropped; none clears them), creating
// each tag that does not exist yet in the next preset colour, and
// reports whether the task's tags changed: ErrBadTag or ErrTooManyTags
// for bad names, ErrNoTask when there is no such task, ErrTaskArchived
// for an archived one. A change marks the task changed (updated_at).
func (s *Store) SetTaskTags(ctx context.Context, id int64, names []string) (bool, error) {
	tags, err := NormalizeTags(names)
	if err != nil {
		return false, err
	}
	var changed bool
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var archived bool
		if err := tx.QueryRow(ctx, lockTaskForTags, id).Scan(&archived); err != nil {
			return err
		}
		if archived {
			return ErrTaskArchived
		}
		changed, err = replaceTaskTags(ctx, tx, id, tags)
		return err
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, ErrNoTask
	case errors.Is(err, ErrTaskArchived):
		return false, err
	case err != nil:
		return false, fmt.Errorf("setting task %d's tags: %w", id, err)
	}
	return changed, nil
}

// replaceTaskTags makes tags (normalized) task id's tags in tx, holding
// tagsLock, and reports whether they changed.
func replaceTaskTags(ctx context.Context, tx pgx.Tx, id int64, tags []string) (bool, error) {
	if err := lockTags(ctx, tx); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, createTags, tags, ColorPresets); err != nil {
		return false, err
	}
	removed, err := tx.Exec(ctx, `DELETE FROM task_tags WHERE task_id = $1 AND tag <> ALL($2::text[])`, id, tags)
	if err != nil {
		return false, err
	}
	added, err := tx.Exec(ctx, `INSERT INTO task_tags (task_id, tag) SELECT $1, unnest($2::text[])
		ON CONFLICT DO NOTHING`, id, tags)
	if err != nil {
		return false, err
	}
	if removed.RowsAffected()+added.RowsAffected() == 0 {
		return false, nil
	}
	_, err = tx.Exec(ctx, `UPDATE tasks SET updated_at = now() WHERE id = $1`, id)
	return err == nil, err
}
