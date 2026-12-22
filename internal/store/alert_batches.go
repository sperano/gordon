package store

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/run"
)

// MaxOpenAlertBatches bounds the open batches one alert pass reads, the
// unsettled first: a day makes at most the daily run limit's, and a
// settled batch the owner holds is not read.
const MaxOpenAlertBatches = 100

// TriageFileTool is the cluster triage's MCP tool that files a triage
// task (internal/mcp's ToolFileTriageTask): its create-task commands
// are keyed mcp-<tool>-<request id>.
const TriageFileTool = "file_triage_task"

// AlertBatchState is an open batch (its task neither closed nor
// deleted) as the alert pass reads it.
type AlertBatchState struct {
	ID int64
	// Task is the batch task's Gordon id.
	Task      int64
	CreatedAt time.Time
	Causes    []string
	// Labels are the batch task's labels, by title.
	Labels []string
	// Settled is set once the summary of a succeeded run is recorded:
	// the batch links nothing more and closes once its links are closed.
	Settled bool
	// Run is its newest triage run, nil while none is recorded.
	Run *AlertBatchRun
	// Live reports a run of its task not finished: the triage run, or
	// one the owner started on it.
	Live bool
	// FilingsPending reports a triage filing received before Run ended
	// whose task is still to create: its run's outcome is not known yet.
	FilingsPending bool
	// Found are the triage tasks holding one of Causes, by cause, oldest
	// first; Linked the tasks related to the batch task.
	Found  []AlertFoundTask
	Linked []AlertTaskRef
}

// AlertBatchRun is a batch's triage run: its name, whether it finished
// and, once it has, whether it failed (any end but Succeeded).
type AlertBatchRun struct {
	Name             string
	Finished, Failed bool
	// EndedAt is when it was recorded finished.
	EndedAt time.Time
}

// AlertTaskRef is a task the alert pass links or names: its Gordon id,
// project, title and whether it is closed.
type AlertTaskRef struct {
	ID             int64
	Project, Title string
	Closed         bool
}

// AlertFoundTask is a triage task holding a batch's cause key, and
// when it was created.
type AlertFoundTask struct {
	Cause     string
	Task      AlertTaskRef
	CreatedAt time.Time
}

// AlertLink is a related relation the pass adds between two tasks, by
// Gordon id.
type AlertLink struct {
	Task, Other int64
}

// readOpenBatches reads the open batches, each with its run, links and
// found triage tasks. A settled batch whose task carries the no-agent
// label has nothing left to do and is skipped; the unsettled come
// first, so the settled ones waiting on their links never hold a new
// batch out of the bound.
func readOpenBatches(ctx context.Context, tx pgx.Tx, labels AlertLabels) ([]AlertBatchState, error) {
	rows, err := tx.Query(ctx, `SELECT b.id, t.id, b.created_at, b.causes, b.settled_at IS NOT NULL,
			coalesce((SELECT array_agg(l.title ORDER BY l.title) FROM task_labels l WHERE l.task_id = t.id), '{}')
		FROM alert_batches b JOIN tasks t ON t.id = b.task_id
		WHERE t.deleted_at IS NULL AND t.status <> ALL($1)
			AND NOT (b.settled_at IS NOT NULL AND $3 <> ''
				AND EXISTS (SELECT 1 FROM task_labels l WHERE l.task_id = t.id AND l.title = $3))
		ORDER BY b.settled_at IS NOT NULL, b.id LIMIT $2`, closedStatuses, MaxOpenAlertBatches, labels.NoAgent)
	if err != nil {
		return nil, err
	}
	batches, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AlertBatchState, error) {
		var b AlertBatchState
		err := r.Scan(&b.ID, &b.Task, &b.CreatedAt, &b.Causes, &b.Settled, &b.Labels)
		b.CreatedAt = b.CreatedAt.UTC()
		return b, err
	})
	if err != nil {
		return nil, err
	}
	for i := range batches {
		if err := readBatchState(ctx, tx, labels.Triage, &batches[i]); err != nil {
			return nil, fmt.Errorf("alert batch %d: %w", batches[i].ID, err)
		}
	}
	return batches, nil
}

func readBatchState(ctx context.Context, tx pgx.Tx, label string, b *AlertBatchState) error {
	if err := batchRun(ctx, tx, b); err != nil {
		return err
	}
	if b.Run != nil && b.Run.Finished {
		if err := tx.QueryRow(ctx, filingsPendingSQL, triageFilingPattern(), b.Run.EndedAt).
			Scan(&b.FilingsPending); err != nil {
			return err
		}
	}
	var err error
	if b.Linked, err = batchLinks(ctx, tx, b.Task); err != nil {
		return err
	}
	b.Found, err = foundTriageTasks(ctx, tx, label, b.Causes)
	return err
}

// batchRun reads the batch's newest triage run (a limit restart's
// retry is a run of its own) and whether any run of its task is live.
func batchRun(ctx context.Context, tx pgx.Tx, b *AlertBatchState) error {
	var r AlertBatchRun
	var phase string
	err := tx.QueryRow(ctx, `SELECT name, state = 'finished', phase, updated_at FROM runs
		WHERE family = $1 AND identity->>'batch' = $2 ORDER BY created_at DESC, name DESC LIMIT 1`,
		string(run.AlertTriage), strconv.FormatInt(b.ID, 10)).Scan(&r.Name, &r.Finished, &phase, &r.EndedAt)
	switch {
	case err == pgx.ErrNoRows:
	case err != nil:
		return err
	default:
		r.Failed, r.EndedAt = r.Finished && phase != kelos.PhaseSucceeded, r.EndedAt.UTC()
		b.Run = &r
	}
	return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM runs
		WHERE identity->>'task_id' = $1 AND state <> 'finished')`, strconv.FormatInt(b.Task, 10)).Scan(&b.Live)
}

// filingsPendingSQL reports a triage filing ($1, its delivery key's
// pattern) received by $2 that is not decided yet, or whose create-task
// is not written yet: a dead one (failed) creates nothing more.
const filingsPendingSQL = `SELECT EXISTS (SELECT 1 FROM inbox
		WHERE state = 'pending' AND delivery_key LIKE $1 AND received_at <= $2)
	OR EXISTS (SELECT 1 FROM actions a JOIN inbox i ON i.id = a.inbox_id
		WHERE a.state IN ('pending', 'running', 'ambiguous') AND a.kind = '` + string(action.CreateTask) + `'
			AND i.delivery_key LIKE $1 AND i.received_at <= $2)`

// triageFilingPattern matches the delivery key of every triage filing.
func triageFilingPattern() string {
	return event.ProjectCommandKey("%", escapeLike(event.AgentKeyPrefix+TriageFileTool+"-")) + "%"
}

// batchLinks are the open and closed tasks related to the batch task.
func batchLinks(ctx context.Context, tx pgx.Tx, task int64) ([]AlertTaskRef, error) {
	rows, err := tx.Query(ctx, `SELECT o.id, o.project, o.title, o.status = ANY($2)
		FROM tasks b JOIN task_relations r ON r.kind = 'related' AND b.id IN (r.task_id, r.other_id)
		JOIN tasks o ON o.id = CASE WHEN r.task_id = b.id THEN r.other_id ELSE r.task_id END
		WHERE b.id = $1 AND o.deleted_at IS NULL ORDER BY o.id`, task, closedStatuses)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanAlertTaskRef)
}

func scanAlertTaskRef(r pgx.CollectableRow) (AlertTaskRef, error) {
	var t AlertTaskRef
	err := r.Scan(&t.ID, &t.Project, &t.Title, &t.Closed)
	return t, err
}

// foundTriageTasksQuery is foundTriageTasks' read: for each cause of $2
// in order, the tasks not deleted carrying label $1 whose description
// contains it, by id; $3 are the closed statuses.
const foundTriageTasksQuery = `SELECT k.key, t.id, t.project, t.title, t.status = ANY($3), t.created_at, coalesce(t.description, '')
	FROM ` + withLabel + `
	CROSS JOIN unnest($2::text[]) WITH ORDINALITY AS k(key, n)
	WHERE l.title = $1 AND t.deleted_at IS NULL AND position(k.key in coalesce(t.description, '')) > 0
	ORDER BY k.n, t.id`

// foundTriageTasks are the tasks carrying label whose description holds
// one of causes on its own (holdsKey), by cause then Gordon id.
func foundTriageTasks(ctx context.Context, tx pgx.Tx, label string, causes []string) ([]AlertFoundTask, error) {
	rows, err := tx.Query(ctx, foundTriageTasksQuery, label, causes, closedStatuses)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (found AlertFoundTask, err error) {
		var description string
		err = r.Scan(&found.Cause, &found.Task.ID, &found.Task.Project, &found.Task.Title,
			&found.Task.Closed, &found.CreatedAt, &description)
		found.CreatedAt = found.CreatedAt.UTC()
		if err == nil && !holdsKey(description, found.Cause) {
			found.Cause = ""
		}
		return found, err
	})
	out := all[:0]
	for _, f := range all {
		if f.Cause != "" {
			out = append(out, f)
		}
	}
	return out, err
}

// holdsKey reports whether description holds cause key key on its own:
// with no key character right before or after it.
func holdsKey(description, key string) bool {
	return keyPattern(key).MatchString(description)
}

func keyPattern(key string) *regexp.Regexp {
	return regexp.MustCompile(`(^|[^` + keyChars + `])` + regexp.QuoteMeta(key) + `($|[^` + keyChars + `])`)
}

// applyBatchPlan adds the plan's links, marks its batches settled and
// closes its batch tasks; the notices are recorded with the pass's.
func applyBatchPlan(ctx context.Context, tx pgx.Tx, now time.Time, p AlertPlan) error {
	for _, l := range p.Links {
		if _, err := tx.Exec(ctx, `INSERT INTO task_relations (task_id, kind, other_id)
			VALUES (least($1::bigint, $2::bigint), 'related', greatest($1::bigint, $2::bigint)) ON CONFLICT DO NOTHING`,
			l.Task, l.Other); err != nil {
			return fmt.Errorf("link task %d to %d: %w", l.Task, l.Other, err)
		}
	}
	if len(p.Settle) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE alert_batches SET settled_at = $2 WHERE id = ANY($1) AND settled_at IS NULL`,
			p.Settle, now); err != nil {
			return err
		}
	}
	for _, key := range p.Close {
		if err := closeTask(ctx, tx, key); err != nil {
			return fmt.Errorf("close alert batch task %d: %w", key, err)
		}
	}
	return nil
}
