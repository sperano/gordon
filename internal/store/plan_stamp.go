package store

import (
	"context"
	"time"
)

// PlanStamp is what changes on a task's plan and planning whenever
// either does: the latest and approved revisions' numbers (0 for none),
// whether the approved one was applied, and the latest planning
// request's state and last change ("" and nil for a task never
// planned). The task page's event stream compares one with the next
// to tell the page to read the plan again.
type PlanStamp struct {
	Latest        int
	Approved      int
	Applied       bool
	PlanningState string
	PlanningAt    *time.Time
}

// PlanStampOf reads task's (its Gordon id) PlanStamp in one statement;
// a task without a plan or planning, or no task at all, reads the zero
// stamp.
func (s *Store) PlanStampOf(ctx context.Context, task int64) (PlanStamp, error) {
	var p PlanStamp
	err := s.pool.QueryRow(ctx, `SELECT coalesce(p.latest, 0), coalesce(p.approved_revision, 0),
			coalesce(p.applied_at IS NOT NULL, false), coalesce(g.state, ''), g.updated_at
		FROM (VALUES ($1::bigint)) AS t (id)
		LEFT JOIN task_plans p ON p.task_id = t.id
		LEFT JOIN task_planning g ON g.task_id = t.id`, task).
		Scan(&p.Latest, &p.Approved, &p.Applied, &p.PlanningState, &p.PlanningAt)
	return p, err
}
