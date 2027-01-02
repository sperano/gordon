package store

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// Ledger answers the router's questions about handled work from the
// store. The router's Ledger cannot fail, so the first query error is kept
// in Err and every later answer is false: a caller that sees Err must not
// act on the decision (it read an incomplete ledger) and retries instead.
type Ledger struct {
	ctx context.Context
	q   querier
	Err error
}

// Ledger returns a ledger reading the store under ctx.
func (s *Store) Ledger(ctx context.Context) *Ledger { return &Ledger{ctx: ctx, q: s.pool} }

func (l *Ledger) exists(sql string, arg any) bool {
	if l.Err != nil {
		return false
	}
	var ok bool
	if err := l.q.QueryRow(l.ctx, sql, arg).Scan(&ok); err != nil {
		l.Err = err
		return false
	}
	return ok
}

// SeenDelivery reports whether a delivery with this key was already
// decided. The inbox stores each key once, so the row being decided is
// the only one and is still pending.
func (l *Ledger) SeenDelivery(key string) bool {
	return l.exists(`SELECT EXISTS (SELECT 1 FROM inbox WHERE delivery_key = $1 AND state <> 'pending')`, key)
}

// HandledRequest reports whether the owner request was already handled.
func (l *Ledger) HandledRequest(key string) bool {
	return l.exists(`SELECT EXISTS (SELECT 1 FROM requests WHERE request_key = $1)`, key)
}

// Run returns the run record of a Task name.
func (l *Ledger) Run(name string) (route.RunRecord, bool) {
	if l.Err != nil {
		return route.RunRecord{}, false
	}
	rec, ok, err := runRecord(l.ctx, l.q, name, false)
	if err != nil {
		l.Err = err
	}
	return rec, ok
}

// runRecord reads a run; lock takes its row lock inside a transaction.
func runRecord(ctx context.Context, q querier, name string, lock bool) (route.RunRecord, bool, error) {
	sql := `SELECT state, task_exists FROM runs WHERE name = $1`
	if lock {
		sql += ` FOR UPDATE`
	}
	var state string
	rec := route.RunRecord{Name: name}
	err := q.QueryRow(ctx, sql, name).Scan(&state, &rec.Exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return route.RunRecord{}, false, nil
	}
	if err != nil {
		return route.RunRecord{}, false, err
	}
	rec.Active = state != runFinished
	return rec, true, nil
}

// TaskRuns returns the runs of a task in the given families, each with
// the project it was submitted in.
func (l *Ledger) TaskRuns(taskID int64, families []run.Family) []route.RunRecord {
	if l.Err != nil {
		return nil
	}
	rows, err := l.q.Query(l.ctx, `SELECT name, state, task_exists, family, project,
			coalesce((identity->>'message_id')::bigint, 0) FROM runs
		WHERE identity->>'task_id' = $1 AND family = ANY($2) ORDER BY name`, strconv.FormatInt(taskID, 10), familyNames(families))
	if err != nil {
		l.Err = err
		return nil
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (route.RunRecord, error) {
		rec := route.RunRecord{TaskID: taskID}
		var state, family string
		err := r.Scan(&rec.Name, &state, &rec.Exists, &family, &rec.Project, &rec.Message)
		rec.Active, rec.Family = state != runFinished, run.Family(family)
		return rec, err
	})
	if err != nil {
		l.Err = err
		return nil
	}
	return out
}

// prFamilies are the families whose runs work on a Workspace's pull
// request.
var prFamilies = []string{string(run.PRFollowUp), string(run.PRReview), string(run.PRConflict)}

// PRRuns returns the runs of a Workspace's pull request: its follow-ups,
// reviews and conflict runs.
func (l *Ledger) PRRuns(workspace string, pr int) []route.RunRecord {
	if l.Err != nil {
		return nil
	}
	rows, err := l.q.Query(l.ctx, `SELECT name, state, task_exists, family FROM runs
		WHERE family = ANY($1) AND identity->>'workspace' = $2 AND identity->>'pr' = $3 ORDER BY name`,
		prFamilies, workspace, strconv.Itoa(pr))
	if err != nil {
		l.Err = err
		return nil
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (route.RunRecord, error) {
		rec := route.RunRecord{Workspace: workspace, PR: pr}
		var state, family string
		err := r.Scan(&rec.Name, &state, &rec.Exists, &family)
		rec.Active, rec.Family = state != runFinished, run.Family(family)
		return rec, err
	})
	if err != nil {
		l.Err = err
		return nil
	}
	return out
}

// TaskPRRuns returns the pull-request runs the task leads: its
// follow-ups, reviews and conflict runs, whose Gordon task id is the
// task's, ordered by name.
func (l *Ledger) TaskPRRuns(taskID int64) []route.RunRecord {
	if l.Err != nil {
		return nil
	}
	rows, err := l.q.Query(l.ctx, `SELECT name, state, task_exists, family FROM runs
		WHERE family = ANY($1) AND identity->>'gordon_task_id' = $2 ORDER BY name`,
		prFamilies, strconv.FormatInt(taskID, 10))
	if err != nil {
		l.Err = err
		return nil
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (route.RunRecord, error) {
		rec := route.RunRecord{TaskID: taskID}
		var state, family string
		err := r.Scan(&rec.Name, &state, &rec.Exists, &family)
		rec.Active, rec.Family = state != runFinished, run.Family(family)
		return rec, err
	})
	if err != nil {
		l.Err = err
		return nil
	}
	return out
}

// TaskStatus returns a task's row status, "" when it has no row.
func (l *Ledger) TaskStatus(taskID int64) string {
	if l.Err != nil {
		return ""
	}
	var status string
	err := l.q.QueryRow(l.ctx, `SELECT status FROM tasks WHERE id = $1`, taskID).Scan(&status)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		l.Err = err
	}
	return status
}

// TaskArchived reports whether a task's row is archived (the
// import's read-only tasks); false for a task without a row.
func (l *Ledger) TaskArchived(taskID int64) bool {
	return l.exists(`SELECT EXISTS (SELECT 1 FROM tasks WHERE id = $1 AND archived_at IS NOT NULL)`, taskID)
}

// TaskDeleted reports whether a task's row was deleted (the
// delete command); false for a task without a row.
func (l *Ledger) TaskDeleted(taskID int64) bool {
	return l.exists(`SELECT EXISTS (SELECT 1 FROM tasks WHERE id = $1 AND deleted_at IS NOT NULL)`, taskID)
}
