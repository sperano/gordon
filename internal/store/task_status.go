package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
)

// taskModes maps the mode a task's start runs in to its task mode: an
// ops target's run is an ops task's (its target: profile.TargetOf).
var taskModes = map[profile.Mode]TaskMode{
	profile.ModeImplement:    ModeDo,
	profile.ModeDiscuss:      ModeDiscuss,
	profile.ModeOps:          ModeOps,
	profile.ModeAWSApply:     ModeOps,
	profile.ModeAnsibleApply: ModeOps,
}

// ModeOf is the task mode of start mode m: do for a mode no task starts
// in, so a row is never refused for its mode.
func ModeOf(m profile.Mode) TaskMode {
	if mode, ok := taskModes[m]; ok {
		return mode
	}
	return ModeDo
}

// changeStatus writes the decision's status change, if any (with the
// row marked deleted for a delete's), and reports whether the row's
// status changed.
func changeStatus(ctx context.Context, tx pgx.Tx, dec route.Decision) (bool, error) {
	if dec.StatusChange == nil {
		return false, nil
	}
	changed, err := applyStatus(ctx, tx, dec.StatusChange)
	if err != nil || !dec.StatusChange.Delete {
		return changed, err
	}
	return changed, markDeleted(ctx, tx, dec.StatusChange.TaskID)
}

// markDeleted marks the task's row deleted (a delete command's
// status change); a row deleted already keeps its first time.
func markDeleted(ctx context.Context, tx pgx.Tx, vikunjaID int64) error {
	_, err := tx.Exec(ctx, `UPDATE tasks SET deleted_at = now(), updated_at = now()
		WHERE task_key = $1 AND deleted_at IS NULL`, vikunjaID)
	if err != nil {
		return fmt.Errorf("mark task %d deleted: %w", vikunjaID, err)
	}
	return nil
}

// seedTaskSQL creates the row of task key $1 when no task has it, from
// its seed (project $2, title $3, mode $5 and ops target $7), in status
// $4, its agent, effort and fix-suggestions flag its project's defaults
// ($6 without settings); a task with a row keeps it as it is, a Gordon-only
// task (whose task key $1 is) included, and spends no Gordon id
// (upsertTasks says why).
const seedTaskSQL = `INSERT INTO tasks
		(task_key, project, title, status, mode, agent, effort, flag_fix_suggestions, ops_target)
	SELECT $1, $2, $3, $4, $5, ps.default_agent, ps.default_effort, coalesce(ps.fix_suggestions, $6), nullif($7, '')
	FROM (SELECT $2::text AS project) p LEFT JOIN project_settings ps ON ps.project = p.project
	WHERE NOT EXISTS (SELECT 1 FROM tasks WHERE task_key = $1)
	ON CONFLICT (task_key) DO NOTHING`

// applyStatus sets the task row's status to c's when the row's is one of
// c.From (any when empty), or creates the row in that status from c.Seed
// when the task has none (its agent, effort and fix-suggestions flag its
// project's defaults); it reports whether the row's status changed. The
// global chat task's status is never written.
func applyStatus(ctx context.Context, tx pgx.Tx, c *route.StatusChange) (bool, error) {
	if s := c.Seed; s != nil {
		tag, err := tx.Exec(ctx, seedTaskSQL, c.TaskID, s.Project, s.Title, c.Status, string(ModeOf(s.Mode)),
			DefaultFixSuggestions, string(profile.TargetOf(s.Mode)))
		if err != nil {
			return false, err
		}
		if tag.RowsAffected() > 0 {
			return true, fireWakesOf(ctx, tx, []int64{c.TaskID})
		}
	}
	// The row is locked even when its status stays, so a retraction
	// settling the task's status (SettleTaskStatus) sees this decision's
	// runs or comes before it.
	if err := lockTaskRow(ctx, tx, c.TaskID); err != nil {
		return false, err
	}
	if c.UnlessWaking {
		var waking bool
		if err := tx.QueryRow(ctx, waitingForSubtasks, c.TaskID).Scan(&waking); err != nil || waking {
			return false, err
		}
	}
	status, err := targetStatus(ctx, tx, c)
	if err != nil {
		return false, err
	}
	from := c.From
	if from == nil {
		from = []string{}
	}
	tag, err := tx.Exec(ctx, `UPDATE tasks SET status = $2, updated_at = now()
		WHERE task_key = $1 AND status <> $2 AND (cardinality($3::text[]) = 0 OR status = ANY($3))
			AND origin IS DISTINCT FROM '`+string(OriginGlobalChat)+`'`,
		c.TaskID, status, from)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	// The new status may settle an agent's subtask: its parent's wake is
	// tried after the row is written (subtask_wakes.go).
	return true, fireWakesOf(ctx, tx, []int64{c.TaskID})
}

// prOpenedEvents are the transcript's pull request events that leave the
// pull request open (internal/transcript's PROpened and PRReopened).
var prOpenedEvents = []string{"opened", "reopened"}

// targetStatus is the status c sets: review instead of c.Status when
// c.ReviewIfPROpen and the newest pull request event of the task's
// transcript (ids follow the commit order) opened its pull request.
func targetStatus(ctx context.Context, tx pgx.Tx, c *route.StatusChange) (string, error) {
	if !c.ReviewIfPROpen {
		return c.Status, nil
	}
	var open bool
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT detail = ANY($3) FROM transcript_entries
		WHERE vikunja_id = $1 AND kind = $2 ORDER BY id DESC LIMIT 1), false)`,
		c.TaskID, string(KindPREvent), prOpenedEvents).Scan(&open)
	if err != nil || !open {
		return c.Status, err
	}
	return route.StatusReview, nil
}

// ChangeRunStatus writes a status change a run's end makes (no decision
// carries it). inboxID, the run generation's inbox row, is no longer
// written to: the change queues no action.
func (s *Store) ChangeRunStatus(ctx context.Context, inboxID int64, c route.StatusChange) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := changeStatus(ctx, tx, route.Decision{StatusChange: &c})
		return err
	})
}
