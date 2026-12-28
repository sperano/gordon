package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/route"
)

// MaxPlanRevisionsPerTask bounds the revisions a task's plan may have:
// a Session in a loop cannot grow one without end.
const MaxPlanRevisionsPerTask = 32

// Refusals of ProposePlan.
var (
	// ErrPlanTaskClosed refuses a plan for a done or won't-do task.
	ErrPlanTaskClosed = errors.New("task is closed")
	// ErrNotDoTask refuses a plan for a task that is not a do task.
	ErrNotDoTask = errors.New("task is not a do task")
	// ErrPlanApproved refuses a revision once one is approved: the
	// approved plan's work is under way.
	ErrPlanApproved = errors.New("task's plan is approved")
	// ErrPlanLimit refuses a revision past MaxPlanRevisionsPerTask.
	ErrPlanLimit = errors.New("task's plan has its most revisions")
)

// ErrNoPlanApproval is an apply-plan of a revision the task's plan has
// not approved: it can never apply.
var ErrNoPlanApproval = errors.New("no such approved plan revision")

// planRevisionColumns are plan_revisions' columns a revision reads, in
// scanRevision's order.
const planRevisionColumns = `revision, title, brief, outcome, scope, exclusions, acceptance, assumptions, questions,
	shape, agent, effort, cores, memory, rationale, children`

// ProposePlan records rev as the next revision of task's plan, proposed
// by author (the ask's agent), and returns its number: the head's latest
// plus one (1 for the first), taken in the head's own update, so two
// proposals never share one. rev's number is ignored. Refused with
// ErrNoTask, ErrTaskArchived, ErrPlanTaskClosed, ErrNotDoTask,
// ErrPlanApproved and ErrPlanLimit, and for a planning request's plan
// (request, its key; "" for an ordinary ask's) ErrPlanningSuperseded once
// that request is no longer pending; the revision is written once and
// never changed.
func (s *Store) ProposePlan(ctx context.Context, task int64, rev route.PlanRevision, author, request string) (int, error) {
	children, err := json.Marshal(nonNilChildren(rev.Children))
	if err != nil {
		return 0, err
	}
	var number int
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := plannable(ctx, tx, task); err != nil {
			return err
		}
		// The plan's head before the request: an approval takes them in
		// that order (recordPlan, then recordPlanning), so the two never
		// wait on each other.
		if err := lockPlanHead(ctx, tx, task); err != nil {
			return err
		}
		if err := pendingPlanRequest(ctx, tx, task, request); err != nil {
			return err
		}
		if number, err = nextRevision(ctx, tx, task); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO plan_revisions (task_id, revision, title, brief, outcome, scope,
				exclusions, acceptance, assumptions, questions, shape, agent, effort, cores, memory, rationale,
				children, author)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`,
			task, number, rev.Title, rev.Brief, rev.Outcome, rev.Scope, nonNil(rev.Exclusions),
			nonNil(rev.Acceptance), nonNil(rev.Assumptions), nonNil(rev.Questions), rev.Shape, rev.Task.Agent,
			rev.Task.Effort, rev.Task.Cores, rev.Task.Memory, rev.Rationale, children, author)
		return err
	})
	return number, err
}

// plannable refuses a plan for a task that may not take one: missing,
// archived, closed or not a do task.
func plannable(ctx context.Context, tx pgx.Tx, task int64) error {
	var archived, closed bool
	var mode string
	err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL, status IN ('done', 'wont_do'), mode
		FROM tasks WHERE id = $1`, task).Scan(&archived, &closed, &mode)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNoTask
	case err != nil:
		return fmt.Errorf("reading task %d for its plan: %w", task, err)
	case archived:
		return ErrTaskArchived
	case closed:
		return ErrPlanTaskClosed
	case mode != string(ModeDo):
		return ErrNotDoTask
	}
	return nil
}

// lockPlanHead locks task's plan head, when it has one, until tx ends.
func lockPlanHead(ctx context.Context, tx pgx.Tx, task int64) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM task_plans WHERE task_id = $1 FOR UPDATE`, task)
	if err != nil {
		return fmt.Errorf("locking task %d's plan: %w", task, err)
	}
	return nil
}

// nextRevision takes the next revision number of task's plan in its
// head's row, which it creates for the first; ErrPlanApproved once one
// is approved, ErrPlanLimit past MaxPlanRevisionsPerTask.
func nextRevision(ctx context.Context, tx pgx.Tx, task int64) (int, error) {
	var number int
	var approved bool
	err := tx.QueryRow(ctx, `INSERT INTO task_plans (task_id, latest) VALUES ($1, 1)
		ON CONFLICT (task_id) DO UPDATE SET latest = task_plans.latest + 1, updated_at = now()
			WHERE task_plans.approved_revision IS NULL AND task_plans.latest < $2
		RETURNING latest, false`, task, MaxPlanRevisionsPerTask).Scan(&number, &approved)
	if !errors.Is(err, pgx.ErrNoRows) {
		return number, err
	}
	if err := tx.QueryRow(ctx, `SELECT approved_revision IS NOT NULL FROM task_plans WHERE task_id = $1`,
		task).Scan(&approved); err != nil {
		return 0, err
	}
	if approved {
		return 0, ErrPlanApproved
	}
	return 0, ErrPlanLimit
}

// nonNilChildren is children, or an empty list for nil.
func nonNilChildren(children []route.PlanChild) []route.PlanChild {
	if children == nil {
		return []route.PlanChild{}
	}
	for i := range children {
		if children[i].BlockedBy == nil {
			children[i].BlockedBy = []int{}
		}
	}
	return children
}

// PlanStateOf is what a plan command reads of task's plan: its latest
// and approved revisions' numbers, and revision (nil when the plan has
// none of that number). A task without a plan reads Latest 0.
func (s *Store) PlanStateOf(ctx context.Context, task int64, revision int) (route.PlanState, error) {
	var p route.PlanState
	err := s.pool.QueryRow(ctx, `SELECT latest, coalesce(approved_revision, 0), coalesce(kept_revision, 0)
		FROM task_plans WHERE task_id = $1`, task).Scan(&p.Latest, &p.Approved, &p.Kept)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return route.PlanState{}, nil
	case err != nil:
		return route.PlanState{}, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+planRevisionColumns+` FROM plan_revisions
		WHERE task_id = $1 AND revision = $2`, task, revision)
	if err != nil {
		return route.PlanState{}, err
	}
	revs, err := pgx.CollectRows(rows, scanRevision)
	if err != nil {
		return route.PlanState{}, err
	}
	if len(revs) == 1 {
		p.Revision = &revs[0]
	}
	return p, nil
}

// scanRevision scans planRevisionColumns.
func scanRevision(row pgx.CollectableRow) (route.PlanRevision, error) {
	var r route.PlanRevision
	var children []byte
	err := row.Scan(&r.Revision, &r.Title, &r.Brief, &r.Outcome, &r.Scope, &r.Exclusions, &r.Acceptance,
		&r.Assumptions, &r.Questions, &r.Shape, &r.Task.Agent, &r.Task.Effort, &r.Task.Cores, &r.Task.Memory,
		&r.Rationale, &children)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(children, &r.Children); err != nil {
		return r, fmt.Errorf("plan revision %d's children: %w", r.Revision, err)
	}
	return r, nil
}

// recordPlan records a decision's plan approval (route.PlanApproval) in
// its transaction, while its revision is still the task's latest and no
// revision is approved; else it turns the decision, in place, into the
// refusal the router would now decide (route.ReasonPlanApproved, a
// duplicate, or route.ReasonPlanChanged), with none of its writes.
func recordPlan(ctx context.Context, tx pgx.Tx, dec *route.Decision) error {
	p := dec.Plan
	if p == nil {
		return nil
	}
	resolved, err := json.Marshal(p.Resolved)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE task_plans SET approved_revision = $2, approved_by = $3, approved_at = now(),
			resolved = $4, updated_at = now()
		WHERE task_id = $1 AND latest = $2 AND approved_revision IS NULL`, p.Task, p.Revision, p.By, resolved)
	if err != nil || tag.RowsAffected() == 1 {
		return err
	}
	var approved int
	err = tx.QueryRow(ctx, `SELECT coalesce(approved_revision, 0) FROM task_plans WHERE task_id = $1`,
		p.Task).Scan(&approved)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	dec.Plan = nil
	if approved == p.Revision {
		refuseSubtasks(dec, route.Duplicate, route.ReasonPlanApproved)
		return nil
	}
	refuseSubtasks(dec, route.Stale, route.ReasonPlanChanged)
	return nil
}

// ApplyPlan applies the approved revision of task's plan as apply says,
// once: the task's title, original description and its format kept in
// its plan's head, then its title and description (Markdown, an edit by
// by, which its transcript records) replaced by the revision's, its
// row's agent, effort, cores and memory set to apply's choices when it
// has them, and, with apply.Start, Gordon's own start of the task queued
// (route.PlanStartKey), all in one transaction. An approval applied
// already is left as it is (applied false); a revision not approved
// fails with ErrNoPlanApproval.
func (s *Store) ApplyPlan(ctx context.Context, task int64, revision int, apply route.PlanApply, by string) (applied bool, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var done bool
		err := tx.QueryRow(ctx, `SELECT applied_at IS NOT NULL FROM task_plans
			WHERE task_id = $1 AND approved_revision = $2 FOR UPDATE`, task, revision).Scan(&done)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("%w: task %d revision %d", ErrNoPlanApproval, task, revision)
		case err != nil || done:
			return err
		}
		if err := adoptPlan(ctx, tx, task, apply, by); err != nil {
			return err
		}
		applied = true
		return queuePlanStart(ctx, tx, task, apply)
	})
	return applied, err
}

// adoptPlan keeps the task's title and description in its plan's head,
// then writes apply's to its row.
func adoptPlan(ctx context.Context, tx pgx.Tx, task int64, apply route.PlanApply, by string) error {
	if _, err := tx.Exec(ctx, `UPDATE task_plans p SET original_title = t.title,
			original_description = coalesce(t.description, ''), original_format = t.description_format,
			applied_at = now(), updated_at = now()
		FROM tasks t WHERE p.task_id = $1 AND t.id = $1`, task); err != nil {
		return fmt.Errorf("keeping task %d's original idea: %w", task, err)
	}
	c := route.PlanChoices{}
	if apply.Choices != nil {
		c = *apply.Choices
	}
	_, err := tx.Exec(ctx, `UPDATE tasks SET title = $2, description = $3, description_format = $4,
			description_edited_at = now(), description_edited_by = $5,
			agent = coalesce(nullif($6, ''), agent),
			effort = CASE WHEN $7 THEN nullif($8, '') ELSE effort END,
			cores = CASE WHEN $7 THEN nullif($9, '') ELSE cores END,
			memory = CASE WHEN $7 THEN nullif($10, '') ELSE memory END,
			updated_at = now()
		WHERE id = $1`, task, apply.Title, apply.Description, string(FormatMarkdown), by, c.Agent,
		apply.Choices != nil, c.Effort, c.Cores, c.Memory)
	if err != nil {
		return fmt.Errorf("adopting task %d's plan: %w", task, err)
	}
	return nil
}

// queuePlanStart queues Gordon's own start of the task once a one-task
// plan is applied (apply.Start): its decision reads the row just written.
func queuePlanStart(ctx context.Context, tx pgx.Tx, task int64, apply route.PlanApply) error {
	if !apply.Start {
		return nil
	}
	d, err := StartCommand(planStart(task))
	if err != nil {
		return err
	}
	_, err = enqueue(ctx, tx, []Delivery{d})
	return err
}

// PlanApplied reports whether the approved revision of task's plan was
// applied (ApplyPlan); false for a revision not approved.
func (s *Store) PlanApplied(ctx context.Context, task int64, revision int) (bool, error) {
	var applied bool
	err := s.pool.QueryRow(ctx, `SELECT applied_at IS NOT NULL FROM task_plans
		WHERE task_id = $1 AND approved_revision = $2`, task, revision).Scan(&applied)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return applied, err
}
