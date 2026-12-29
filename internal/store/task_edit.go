package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
)

// EditTask writes the fields of Gordon task id's row that edit sets (an
// agent's edit command), holding target's lock for the edit-task action
// keyed key: its title, its description (HTML, recorded as by's edit in
// the task's transcript when it changes), its effort ("" clears it) and its priority
// ("", from an edit queued before priorities were required, sets
// normal). A field an edit-task of target queued after this
// one also sets is left out: that one carries the later choice. A task
// without a row, or an archived one, is left as it is.
func (s *Store) EditTask(ctx context.Context, target, key string, id int64, edit route.TaskEdit) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := targetLock(ctx, tx, target); err != nil {
			return err
		}
		e, err := unsupersededEdit(ctx, tx, target, key, edit)
		if err != nil || e.Empty() {
			return err
		}
		if _, err := tx.Exec(ctx, editTaskSQL, id, e.Title != nil, deref(e.Title), e.Description != nil,
			deref(e.Description), string(FormatHTML), e.By, e.Effort != nil, deref(e.Effort),
			e.Priority != nil, deref(e.Priority)); err != nil {
			return fmt.Errorf("edit task %d: %w", id, err)
		}
		return nil
	})
}

// editTaskSQL writes an edit's fields ($2, $4, $8 and $10 say which) on
// task $1 unless it is archived; the description's editor and time only
// when the description changes, so a repeated write records no second
// edit.
const editTaskSQL = `UPDATE tasks SET
		title = CASE WHEN $2 THEN $3 ELSE title END,
		description_edited_at = CASE WHEN $4 AND (description, description_format) IS DISTINCT FROM ($5, $6)
			THEN now() ELSE description_edited_at END,
		description_edited_by = CASE WHEN $4 AND (description, description_format) IS DISTINCT FROM ($5, $6)
			THEN $7 ELSE description_edited_by END,
		description = CASE WHEN $4 THEN $5 ELSE description END,
		description_format = CASE WHEN $4 THEN $6 ELSE description_format END,
		effort = CASE WHEN $8 THEN nullif($9, '') ELSE effort END,
		priority = CASE WHEN $10 THEN coalesce(nullif($11, ''), 'normal') ELSE priority END,
		updated_at = now()
	WHERE id = $1 AND archived_at IS NULL`

// TaskEdited reports whether Gordon task id's row has every field of
// edit that no later edit-task of target than the one keyed key sets
// (EditTask's write applied); ErrNoTaskRow when it has no row.
func (s *Store) TaskEdited(ctx context.Context, target, key string, id int64, edit route.TaskEdit) (bool, error) {
	var applied bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		e, err := unsupersededEdit(ctx, tx, target, key, edit)
		if err != nil {
			return err
		}
		var title, description, format, effort, priority string
		err = tx.QueryRow(ctx, `SELECT title, coalesce(description, ''), description_format, coalesce(effort, ''),
				coalesce(priority, '') FROM tasks WHERE id = $1`, id).
			Scan(&title, &description, &format, &effort, &priority)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoTaskRow
		}
		if err != nil {
			return err
		}
		applied = matches(e.Title, title) && matches(e.Description, description) &&
			(e.Description == nil || format == string(FormatHTML)) && matches(e.Effort, effort) &&
			(e.Priority == nil || storedPriority(priority) == storedPriority(*e.Priority))
		return nil
	})
	return applied, err
}

// unsupersededEdit is edit without the fields an edit-task of target
// queued after the one keyed key sets (laterActions).
func unsupersededEdit(ctx context.Context, tx pgx.Tx, target, key string, edit route.TaskEdit) (route.TaskEdit, error) {
	details, err := laterActions(ctx, tx, action.EditTask, target, key)
	if err != nil {
		return route.TaskEdit{}, err
	}
	for _, d := range details {
		var later route.TaskEdit
		if err := json.Unmarshal([]byte(d), &later); err != nil {
			return route.TaskEdit{}, fmt.Errorf("later edit of %s: %w", target, err)
		}
		edit = withoutFields(edit, later)
	}
	return edit, nil
}

// withoutFields is e without the fields later sets.
func withoutFields(e, later route.TaskEdit) route.TaskEdit {
	if later.Title != nil {
		e.Title = nil
	}
	if later.Description != nil {
		e.Description = nil
	}
	if later.Effort != nil {
		e.Effort = nil
	}
	if later.Priority != nil {
		e.Priority = nil
	}
	return e
}

// laterActions are the details of the actions of kind on target queued
// after the one keyed key that are still to run or were made
// (laterAction's).
func laterActions(ctx context.Context, tx pgx.Tx, kind action.Kind, target, key string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT l.detail FROM actions l
			WHERE l.kind = $3 AND l.target = $1
			  AND l.id > (SELECT max(id) FROM actions WHERE kind = $3 AND target = $1 AND key = $2)
			  AND l.state <> 'failed'
			  AND NOT (l.state = 'done' AND l.last_error LIKE '`+cancelledPrefix+`%')
			ORDER BY l.id`, target, key, string(kind))
	if err != nil {
		return nil, fmt.Errorf("reading later %ss: %w", kind, err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// matches reports a field the edit leaves alone, or one the row holds.
func matches(want *string, have string) bool { return want == nil || *want == have }

// deref is *p, "" for nil.
func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// TaskPriorities reads the priority of each of Gordon tasks ids
// (storedPriority's: a NULL one is normal); a task with no row is
// absent.
func (s *Store) TaskPriorities(ctx context.Context, ids []int64) (map[int64]TaskPriority, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, coalesce(priority, '') FROM tasks WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("reading task priorities: %w", err)
	}
	defer rows.Close()
	out := map[int64]TaskPriority{}
	for rows.Next() {
		var id int64
		var p string
		if err := rows.Scan(&id, &p); err != nil {
			return nil, err
		}
		out[id] = storedPriority(p)
	}
	return out, rows.Err()
}
