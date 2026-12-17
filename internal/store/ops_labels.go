package store

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
)

// LegacyOpsLabel is a retired label mode as MoveLabelledOpsTasks reads
// it from the routing configuration (profile.OpsMode's LegacyLabel and
// LegacyOwner): a task of one of Projects carrying Label, created by
// Owner, ran its Target's run.
type LegacyOpsLabel struct {
	Label    string
	Owner    string
	Target   string
	Projects []string
}

// labelledTask is a task carrying a retired label mode's label, as
// MoveLabelledOpsTasks reads it.
type labelledTask struct {
	id      int64
	project string
	creator string
	mode    TaskMode
	labels  []string
}

// movableModes are the task modes whose start could run a label mode's
// run. Ask (answered in its lane) and plan (read-only) never ran one.
var movableModes = []TaskMode{ModeDo, ModeOps, ModeAWSApply, ModeAnsibleApply}

// legacyTarget is the retired label mode t's start ran in, as the
// label routing decided it: none for a task whose mode never ran one
// (ask, plan), one carrying the discuss label, one carrying the labels of
// two modes covering its project (which ran nothing), and one its mode's
// owner did not create.
func legacyTarget(t labelledTask, modes []LegacyOpsLabel, discussLabel string) (LegacyOpsLabel, bool) {
	if !slices.Contains(movableModes, t.mode) || discussLabel != "" && slices.Contains(t.labels, discussLabel) {
		return LegacyOpsLabel{}, false
	}
	var found []LegacyOpsLabel
	for _, m := range modes {
		if m.Label != "" && slices.Contains(m.Projects, t.project) && slices.Contains(t.labels, m.Label) {
			found = append(found, m)
		}
	}
	if len(found) != 1 || found[0].Owner == "" || t.creator != found[0].Owner {
		return LegacyOpsLabel{}, false
	}
	return found[0], true
}

// MoveLabelledOpsTasks moves the tasks the retired label modes routed to
// the ops mode, in one transaction: each task whose label made its start
// its mode's run (legacyTarget) gets mode ops and the mode's target, and
// loses the label, so a later call never moves it back after the owner's
// set-mode. A task the labels did not route that way keeps its labels and
// its mode, but a row of a retired mode (aws-apply, ansible-apply, or ops
// without a target, which only an older release writes) becomes do, as
// its start ran. It returns how many tasks moved to ops.
func (s *Store) MoveLabelledOpsTasks(ctx context.Context, modes []LegacyOpsLabel, discussLabel string) (int, error) {
	var labels []string
	for _, m := range modes {
		if m.Label != "" {
			labels = append(labels, m.Label)
		}
	}
	moved := 0
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tasks, err := labelledTasks(ctx, tx, labels)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			m, ok := legacyTarget(t, modes, discussLabel)
			if !ok {
				continue
			}
			ok, err := moveToOps(ctx, tx, t, m)
			if err != nil {
				return err
			}
			if ok {
				moved++
			}
		}
		_, err = tx.Exec(ctx, `UPDATE tasks SET mode = 'do', updated_at = now()
			WHERE mode IN ('aws-apply', 'ansible-apply') OR (mode = 'ops' AND ops_target IS NULL)`)
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("moving labelled ops tasks: %w", err)
	}
	return moved, nil
}

// labelledTasks reads the tasks without an ops target carrying one of
// labels, each with every label it carries, by Gordon id.
func labelledTasks(ctx context.Context, tx pgx.Tx, labels []string) ([]labelledTask, error) {
	if len(labels) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT t.id, t.project, coalesce(t.created_by, ''), t.mode,
			array_agg(l.title ORDER BY l.title)
		FROM tasks t JOIN task_labels l ON l.task_id = t.id
		WHERE t.ops_target IS NULL AND EXISTS (SELECT 1 FROM task_labels m WHERE m.task_id = t.id AND m.title = ANY($1))
		GROUP BY t.id ORDER BY t.id`, labels)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (labelledTask, error) {
		var t labelledTask
		var mode string
		err := row.Scan(&t.id, &t.project, &t.creator, &mode, &t.labels)
		t.mode = TaskMode(mode)
		return t, err
	})
}

// moveToOps gives task t mode ops and m's target, and takes m's label
// off it, unless the row's mode or ops target changed since labelledTasks
// read it: an owner's set-mode committed meanwhile that changes either
// (the UPDATE re-reads the row it waited for) wins. A set-mode leaving
// both as they were (do on a do task) changes nothing the move sees, so
// the move still applies. moved reports the move.
func moveToOps(ctx context.Context, tx pgx.Tx, t labelledTask, m LegacyOpsLabel) (moved bool, err error) {
	tag, err := tx.Exec(ctx, `UPDATE tasks SET mode = 'ops', ops_target = $2, updated_at = now()
		WHERE id = $1 AND mode = $3 AND ops_target IS NULL`, t.id, m.Target, string(t.mode))
	if err != nil {
		return false, fmt.Errorf("task %d to ops %s: %w", t.id, m.Target, err)
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM task_labels WHERE task_id = $1 AND title = $2`, t.id, m.Label); err != nil {
		return false, fmt.Errorf("label %q off task %d: %w", m.Label, t.id, err)
	}
	return true, nil
}
