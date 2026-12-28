package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// Plan runs: a planning request whose project Session was busy is handed
// to a run of its own (run.TaskPlan). The hand-off (HandPlanToRun) marks
// the request handed, so it is never posted to the Session, and queues
// Gordon's plan-run command, whose decision dispatches the run and makes
// the request planning under it (recordPlanning). The run's end settles
// the request (RecordPlanRunReply), and its Task gone before it was seen
// finish fails it (ObserveRun).

// SyntheticPlanRun is Gordon's own plan-run command (the header's
// value).
const SyntheticPlanRun = "plan-run"

// HandPlanToRun hands c's planning request (c, a plan-run command) to a
// plan run: in one transaction, the task row locked first as every
// planning write takes it, the request still pending and either never
// posted (waiting) or handed already is marked handed, and c queued once
// (its delivery key). It reports whether the request is handed; false
// for a request no longer pending, or one posted to its Session
// (planning, not handed), which stays there.
func (s *Store) HandPlanToRun(ctx context.Context, c event.Command) (bool, error) {
	if c.Name != event.CommandPlanRun {
		return false, fmt.Errorf("hand-off of %s: not a plan-run", c.Name)
	}
	d, err := syntheticCommand(c, SyntheticPlanRun)
	if err != nil {
		return false, err
	}
	handed := false
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockTaskRow(ctx, tx, c.Task); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE task_planning SET handed = true, updated_at = now()
			WHERE task_id = $1 AND request = $2 AND state = ANY($3) AND (handed OR state = $4)`,
			c.Task, c.PlanRequest, route.PlanningPending, route.PlanningWaiting)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		handed = true
		_, err = enqueue(ctx, tx, []Delivery{d})
		return err
	})
	if err != nil {
		return false, fmt.Errorf("handing task %d's planning request to a run: %w", c.Task, err)
	}
	return handed, nil
}

// PlanRunActive reports whether task's planning request is handed to a
// plan run and still pending: the run, queued or under way, has the
// task's conversation, so the task's asks wait for its end.
func (s *Store) PlanRunActive(ctx context.Context, task int64) (bool, error) {
	var active bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM task_planning
		WHERE task_id = $1 AND handed AND state = ANY($2))`, task, route.PlanningPending).Scan(&active)
	return active, err
}

// markPlanRun makes task's pending request request, handed to a plan
// run, planning under the run named name.
func markPlanRun(ctx context.Context, tx pgx.Tx, task int64, request, name string) error {
	_, err := tx.Exec(ctx, `UPDATE task_planning SET state = $4, run_name = $3, updated_at = now()
		WHERE task_id = $1 AND request = $2 AND handed AND state = ANY($5)`,
		task, request, name, route.PlanningActive, route.PlanningPending)
	if err != nil {
		return fmt.Errorf("marking task %d's planning request run %s: %w", task, name, err)
	}
	return nil
}

// failPlanRun fails task's pending request request, handed to a plan
// run, for reason, and notifies the owner where the task stands (the
// backlog), as a planning turn that ended without completing does. The
// caller holds the task row. A request no longer pending, or not handed
// off, is left.
func failPlanRun(ctx context.Context, tx pgx.Tx, task int64, request, reason string) error {
	tag, err := tx.Exec(ctx, `UPDATE task_planning SET state = $3, reason = $4, updated_at = now()
		WHERE task_id = $1 AND request = $2 AND handed AND state = ANY($5)`,
		task, request, route.PlanningFailed, reason, route.PlanningPending)
	if err != nil {
		return fmt.Errorf("failing task %d's planning request: %w", task, err)
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	return notifyAnswer(ctx, tx, task, []TaskStatus{StatusBacklog})
}

// failGonePlanRun fails the pending request whose plan run name's Task is
// gone before it was seen finish (route.PlanningReasonRunGone): deleted,
// or its submission given up. A run that is no plan run, or whose request
// was settled, changes nothing.
func (s *Store) failGonePlanRun(ctx context.Context, name string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var task int64
		var request string
		err := tx.QueryRow(ctx, `SELECT task_id, request FROM task_planning
			WHERE run_name = $1 AND handed AND state = ANY($2)`, name, route.PlanningPending).Scan(&task, &request)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return nil
		case err != nil:
			return err
		}
		if err := lockTaskRow(ctx, tx, task); err != nil {
			return err
		}
		return failPlanRun(ctx, tx, task, request, route.PlanningReasonRunGone)
	})
}

// RecordPlanRunReply records the reply e of a plan run of task's
// planning request request, and settles the request, as RecordPlanReply
// does a Session's: a run that did not succeed fails it for
// route.PlanningReasonRunFailed.
func (s *Store) RecordPlanRunReply(ctx context.Context, e TranscriptEntry, request string, succeeded bool) error {
	return s.recordPlanReply(ctx, e, request, succeeded, route.PlanningReasonRunFailed)
}
