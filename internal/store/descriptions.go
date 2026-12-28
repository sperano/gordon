package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// DescriptionFormat is how a task's description is written (the
// tasks.description_format column).
type DescriptionFormat string

// Description formats: HTML (an imported description, or a create-task's),
// or Markdown written in Gordon (the web app's edit).
const (
	FormatHTML     DescriptionFormat = "html"
	FormatMarkdown DescriptionFormat = "markdown"
)

// DescriptionEditDetail is the detail of the transcript entry an edit
// in Gordon records (a command entry, its body the new Markdown):
// migration v2 0036's trigger writes it.
const DescriptionEditDetail = "edit-description"

// ErrTaskArchived refuses an edit of a task the retired import archived:
// it is read-only.
var ErrTaskArchived = errors.New("task is archived")

// ErrDescriptionLocked refuses a description edit of a task whose work
// began: one out of the backlog (queued, run, finished), or one planned
// (a plan revision proposed, or a plan asked for). Its description is the
// input its run or its plan already read, so it is no longer edited.
var ErrDescriptionLocked = errors.New("task is planned or started: its description is locked")

// TaskDescription is a task's description and its format. Set is false
// for a task whose row has none yet (neither synced, imported nor
// edited): Text is then "".
type TaskDescription struct {
	Text   string
	Format DescriptionFormat
	Set    bool
}

// FillDescription is what a description fills an unset row's with
// (TaskRow.Description): nil for an empty one, which leaves the row
// unset, so a description given later still fills it.
func FillDescription(description string) *string {
	if description == "" {
		return nil
	}
	return &description
}

// scanDescription scans a nullable description and its format.
func scanDescription(text *string, format string) TaskDescription {
	d := TaskDescription{Format: DescriptionFormat(format), Set: text != nil}
	if text != nil {
		d.Text = *text
	}
	return d
}

// TaskDescription reads the description of Gordon task id; ErrNoTask
// when there is none.
func (s *Store) TaskDescription(ctx context.Context, id int64) (TaskDescription, error) {
	var text *string
	var format string
	err := s.pool.QueryRow(ctx, `SELECT description, description_format FROM tasks WHERE id = $1`, id).
		Scan(&text, &format)
	if errors.Is(err, pgx.ErrNoRows) {
		return TaskDescription{}, ErrNoTask
	}
	return scanDescription(text, format), err
}

// TaskBrief is what a run's prompt reads of its task's row: its title and
// description.
type TaskBrief struct {
	Title       string
	Description TaskDescription
}

// TaskBriefByID reads the title and description of the task of Gordon
// id id; ErrNoTask when there is none.
func (s *Store) TaskBriefByID(ctx context.Context, id int64) (TaskBrief, error) {
	var b TaskBrief
	var text *string
	var format string
	err := s.pool.QueryRow(ctx, `SELECT title, description, description_format FROM tasks WHERE id = $1`,
		id).Scan(&b.Title, &text, &format)
	if errors.Is(err, pgx.ErrNoRows) {
		return TaskBrief{}, ErrNoTask
	}
	b.Description = scanDescription(text, format)
	return b, err
}

// EditTaskDescription sets the description of Gordon task id to text,
// Markdown that by wrote in Gordon (the owner in the web app, or an ask's
// agent), unless it already is exactly that: the task sync and the
// import never overwrite it, and the task's transcript records it
// (migration v2 0036's trigger). It reports whether the description
// changed; ErrNoTask when there is no such task, ErrTaskArchived for an
// archived one, ErrDescriptionLocked for one planned or out of the
// backlog. It locks the task row first (FOR UPDATE, which also holds off
// the foreign-key check of a first plan or planning row), then reads the
// row and its plans in later statements, so a task archived, started or
// planned while the edit waits for the lock is refused, never edited.
func (s *Store) EditTaskDescription(ctx context.Context, id int64, text, by string) (bool, error) {
	var changed bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := descriptionEditable(ctx, tx, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE tasks SET description = $2, description_format = $3,
				description_edited_at = now(), description_edited_by = $4, updated_at = now()
			WHERE id = $1 AND (description, description_format) IS DISTINCT FROM ($2, $3)`,
			id, text, string(FormatMarkdown), by)
		changed = tag.RowsAffected() == 1
		return err
	})
	switch {
	case errors.Is(err, ErrNoTask), errors.Is(err, ErrTaskArchived), errors.Is(err, ErrDescriptionLocked):
		return false, err
	case err != nil:
		return false, fmt.Errorf("editing task %d's description: %w", id, err)
	}
	return changed, nil
}

// descriptionEditable locks task id's row until tx ends and refuses an
// edit of its description: ErrNoTask, ErrTaskArchived or
// ErrDescriptionLocked. The plan check runs after the lock, in its own
// statement, so it sees a plan or planning row committed while it waited.
func descriptionEditable(ctx context.Context, tx pgx.Tx, id int64) error {
	var archived, started bool
	err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL, status <> $2 FROM tasks WHERE id = $1 FOR UPDATE`,
		id, string(StatusBacklog)).Scan(&archived, &started)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNoTask
	case err != nil:
		return err
	case archived:
		return ErrTaskArchived
	case started:
		return ErrDescriptionLocked
	}
	var planned bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM task_plans WHERE task_id = $1)
		OR EXISTS (SELECT 1 FROM task_planning WHERE task_id = $1)`, id).Scan(&planned); err != nil {
		return err
	}
	if planned {
		return ErrDescriptionLocked
	}
	return nil
}
