package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// PlanRevisionRecord is one revision of a task's plan as the reads show
// it: the revision, who proposed it and when.
type PlanRevisionRecord struct {
	route.PlanRevision
	Author    string
	CreatedAt time.Time
}

// PlanApprovalRecord is the approval of a task's plan: the revision, the
// command that approved it (its delivery key), when, the choices it
// resolved, and once applied, the title and description the task held
// before (Original, Set false until then).
type PlanApprovalRecord struct {
	Revision   int
	By         string
	ApprovedAt time.Time
	Resolved   route.PlanResolved
	Applied    bool
	Original   OriginalIdea
}

// OriginalIdea is what a task held before its approved plan's title and
// brief replaced it.
type OriginalIdea struct {
	Title       string
	Description TaskDescription
}

// TaskPlan is a task's plan: its revisions, oldest first (the latest is
// the last), its approval (nil before one), and its planning activity
// (nil for a task never planned).
type TaskPlan struct {
	Revisions []PlanRevisionRecord
	Approval  *PlanApprovalRecord
	Planning  *PlanningRecord
}

// Latest is the plan's latest revision, nil for a task without a plan.
func (p TaskPlan) Latest() *PlanRevisionRecord {
	if len(p.Revisions) == 0 {
		return nil
	}
	return &p.Revisions[len(p.Revisions)-1]
}

// PlanOf reads task's plan; a task without one reads an empty plan. The
// revisions, the approval and the planning are read in one snapshot, so
// the approval never names a revision the list lacks.
func (s *Store) PlanOf(ctx context.Context, task int64) (TaskPlan, error) {
	var plan TaskPlan
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT `+planRevisionColumns+`, author, created_at FROM plan_revisions
				WHERE task_id = $1 ORDER BY revision`, task)
			if err != nil {
				return err
			}
			if plan.Revisions, err = pgx.CollectRows(rows, scanRevisionRecord); err != nil {
				return err
			}
			if plan.Approval, err = planApproval(ctx, tx, task); err != nil {
				return err
			}
			plan.Planning, err = planningOf(ctx, tx, task)
			return err
		})
	if err != nil {
		return TaskPlan{}, err
	}
	return plan, nil
}

// scanRevisionRecord scans planRevisionColumns, then the author and the
// creation time.
func scanRevisionRecord(row pgx.CollectableRow) (PlanRevisionRecord, error) {
	var r PlanRevisionRecord
	var children []byte
	err := row.Scan(&r.Revision, &r.Title, &r.Brief, &r.Outcome, &r.Scope, &r.Exclusions, &r.Acceptance,
		&r.Assumptions, &r.Questions, &r.Shape, &r.Task.Agent, &r.Task.Effort, &r.Task.Cores, &r.Task.Memory,
		&r.Rationale, &children, &r.Author, &r.CreatedAt)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(children, &r.Children); err != nil {
		return r, fmt.Errorf("plan revision %d's children: %w", r.Revision, err)
	}
	return r, nil
}

// planApproval reads the approval of task's plan, nil for none.
func planApproval(ctx context.Context, tx pgx.Tx, task int64) (*PlanApprovalRecord, error) {
	var a PlanApprovalRecord
	var resolved []byte
	var title, description, format *string
	err := tx.QueryRow(ctx, `SELECT approved_revision, approved_by, approved_at, resolved, applied_at IS NOT NULL,
			original_title, original_description, original_format
		FROM task_plans WHERE task_id = $1 AND approved_revision IS NOT NULL`, task).
		Scan(&a.Revision, &a.By, &a.ApprovedAt, &resolved, &a.Applied, &title, &description, &format)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(resolved, &a.Resolved); err != nil {
		return nil, fmt.Errorf("task %d's resolved plan: %w", task, err)
	}
	if title != nil && format != nil {
		a.Original = OriginalIdea{Title: *title, Description: scanDescription(description, *format)}
	}
	return &a, nil
}

// planStart is Gordon's own start of a task whose one-task plan was
// applied.
func planStart(task int64) event.Command {
	return event.Command{Key: route.PlanStartKey, Task: task, Name: event.CommandStart}
}
