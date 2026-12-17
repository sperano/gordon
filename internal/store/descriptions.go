package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// DescriptionFormat is how a task's description is written (the
// tasks.description_format column).
type DescriptionFormat string

// Description formats: Vikunja's HTML (the task sync's, the retired
// import's, a create-task's), or Markdown written in Gordon (the web
// app's edit), which the sync never overwrites.
const (
	FormatHTML     DescriptionFormat = "html"
	FormatMarkdown DescriptionFormat = "markdown"
)

// DescriptionEditDetail is the detail of the transcript entry an edit
// in Gordon records (a command entry, its body the new Markdown):
// migration v2 0036's trigger writes it.
const DescriptionEditDetail = "edit-description"

// ErrTaskArchived refuses an edit of a task the Vikunja import archived:
// it is read-only.
var ErrTaskArchived = errors.New("task is archived")

// TaskDescription is a task's description and its format. Set is false
// for a task whose row has none yet (neither synced, imported nor
// edited): Text is then "".
type TaskDescription struct {
	Text   string
	Format DescriptionFormat
	Set    bool
}

// FillDescription is what Vikunja's description fills an unset row's
// with (TaskRow.Description): nil for an empty one, which leaves the row
// unset, so a description written in Vikunja later still fills it.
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

// TaskBriefByVikunjaID reads the title and description of the task row
// mirroring Vikunja task vikunjaID; ErrNoTask when there is none.
func (s *Store) TaskBriefByVikunjaID(ctx context.Context, vikunjaID int64) (TaskBrief, error) {
	var b TaskBrief
	var text *string
	var format string
	err := s.pool.QueryRow(ctx, `SELECT title, description, description_format FROM tasks WHERE task_key = $1`,
		vikunjaID).Scan(&b.Title, &text, &format)
	if errors.Is(err, pgx.ErrNoRows) {
		return TaskBrief{}, ErrNoTask
	}
	b.Description = scanDescription(text, format)
	return b, err
}

// EditTaskDescription sets the description of Gordon task id to text,
// Markdown that by wrote in Gordon, unless it already is exactly
// that: the task sync and the import never overwrite it, and the task's
// transcript records the edit (migration v2 0036's trigger). It reports
// whether the description changed; ErrNoTask when there is no such task,
// ErrTaskArchived for an archived one. The update re-checks archived_at
// on the row it locks, so a task archived while the statement waits for
// the lock is left as it is (reported unchanged), never edited.
func (s *Store) EditTaskDescription(ctx context.Context, id int64, text, by string) (bool, error) {
	return editDescription(ctx, s.pool, id, text, by, noEditLimit)
}

// MaxAskDescriptionEditsPerTask bounds the description edits one ask
// agent makes on one task within AgentCommandWindow
// (EditAskDescription): each changed edit writes a transcript entry of
// up to the description's size, outside the agent command limit's inbox
// rows, so an agent in a loop, or steered by injected text, cannot grow
// the task's transcript without bound.
const MaxAskDescriptionEditsPerTask = 10

// descriptionEditLockPrefix prefixes the advisory lock key that
// serializes the count and the update of one task's ask edits.
const descriptionEditLockPrefix = "gordon-description-edits:"

// noEditLimit is editDescription's limit for an edit counted nowhere
// (the owner's, in the web app).
const noEditLimit = -1

// EditAskDescription is EditTaskDescription for the ask Session of
// agent: a change past the agent's MaxAskDescriptionEditsPerTask edits
// of the task within AgentCommandWindow, counted by their transcript
// entries, is refused with ErrAgentCommandLimit; the text the task
// already has still answers unchanged.
func (s *Store) EditAskDescription(ctx context.Context, id int64, text, agent string) (bool, error) {
	var changed bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))",
			descriptionEditLockPrefix+strconv.FormatInt(id, 10)); err != nil {
			return fmt.Errorf("description edit lock: %w", err)
		}
		var err error
		changed, err = editDescription(ctx, tx, id, text, agent, MaxAskDescriptionEditsPerTask)
		return err
	})
	return changed, err
}

// descriptionQuerier is the pool or a transaction editDescription runs on.
type descriptionQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// editDescription is EditTaskDescription with a limit on by's changed
// edits of the task within AgentCommandWindow (noEditLimit: none),
// refused past it with ErrAgentCommandLimit.
func editDescription(ctx context.Context, q descriptionQuerier, id int64, text, by string, limit int) (bool, error) {
	var archived, limited, changed bool
	err := q.QueryRow(ctx, `WITH t AS (SELECT id, archived_at IS NOT NULL AS archived,
			(description, description_format) IS DISTINCT FROM ($2, $3) AS differs,
			$5 >= 0 AND (SELECT count(*) FROM transcript_entries e WHERE e.vikunja_id = tasks.task_key
				AND e.kind = 'command' AND e.detail = $6 AND e.author = $4
				AND e.at > now() - make_interval(secs => $7)) >= $5 AS at_limit
			FROM tasks WHERE id = $1),
		u AS (UPDATE tasks SET description = $2, description_format = $3, description_edited_at = now(),
				description_edited_by = $4, updated_at = now()
			FROM t WHERE tasks.id = t.id AND NOT t.archived AND NOT t.at_limit AND tasks.archived_at IS NULL
				AND (tasks.description, tasks.description_format) IS DISTINCT FROM ($2, $3)
			RETURNING tasks.id)
		SELECT t.archived, t.differs AND t.at_limit, EXISTS (SELECT 1 FROM u) FROM t`,
		id, text, string(FormatMarkdown), by, limit, DescriptionEditDetail, AgentCommandWindow.Seconds()).
		Scan(&archived, &limited, &changed)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, ErrNoTask
	case err != nil:
		return false, fmt.Errorf("editing task %d's description: %w", id, err)
	case archived:
		return false, ErrTaskArchived
	case limited:
		return false, ErrAgentCommandLimit
	}
	return changed, nil
}
