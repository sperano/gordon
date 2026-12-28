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
// backlog. The update re-checks archived_at and the status on the row it
// locks, so a task archived or started while the statement waits for the
// lock is left as it is (reported unchanged), never edited.
func (s *Store) EditTaskDescription(ctx context.Context, id int64, text, by string) (bool, error) {
	var archived, locked, changed bool
	err := s.pool.QueryRow(ctx, `WITH t AS (SELECT id, archived_at IS NOT NULL AS archived,
				status <> $5 OR EXISTS (SELECT 1 FROM task_plans p WHERE p.task_id = tasks.id)
					OR EXISTS (SELECT 1 FROM task_planning g WHERE g.task_id = tasks.id) AS locked
			FROM tasks WHERE id = $1),
		u AS (UPDATE tasks SET description = $2, description_format = $3, description_edited_at = now(),
				description_edited_by = $4, updated_at = now()
			FROM t WHERE tasks.id = t.id AND NOT t.archived AND NOT t.locked AND tasks.archived_at IS NULL
				AND tasks.status = $5
				AND (tasks.description, tasks.description_format) IS DISTINCT FROM ($2, $3)
			RETURNING tasks.id)
		SELECT t.archived, t.locked, EXISTS (SELECT 1 FROM u) FROM t`,
		id, text, string(FormatMarkdown), by, string(StatusBacklog)).Scan(&archived, &locked, &changed)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, ErrNoTask
	case err != nil:
		return false, fmt.Errorf("editing task %d's description: %w", id, err)
	case archived:
		return false, ErrTaskArchived
	case locked:
		return false, ErrDescriptionLocked
	}
	return changed, nil
}
