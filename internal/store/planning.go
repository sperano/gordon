package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
)

// SupersededDetail is the detail of a planning request's late reply,
// archived as superseded: recorded in the thread, it changes no status
// and notifies nothing.
const SupersededDetail = "ask superseded"

// ErrPlanningSuperseded refuses a planning request's plan proposed once
// the request is no longer pending (superseded, failed, answered, or
// replaced by a newer one).
var ErrPlanningSuperseded = errors.New("planning request is no longer pending")

// PlanningRecord is a task's planning as the reads show it: its latest
// request's key and state, why it was superseded or failed, when it
// was made and last changed, and its base revision (the plan's latest
// revision when it was made, 0 for none): a revision newer than the base
// answers this request.
type PlanningRecord struct {
	Request      string
	State        string
	Reason       string
	RequestedAt  time.Time
	UpdatedAt    time.Time
	BaseRevision int
}

// PlanningStateOf is what a command reads of task's planning: its
// latest request and state (empty for a task never planned), whether its
// plan is approved, and whether the request was handed to a plan run
// (and which).
func (s *Store) PlanningStateOf(ctx context.Context, task int64) (route.PlanningState, error) {
	var p route.PlanningState
	err := s.pool.QueryRow(ctx, `SELECT coalesce(p.request, ''), coalesce(p.state, ''),
			EXISTS (SELECT 1 FROM task_plans WHERE task_id = $1 AND approved_revision IS NOT NULL),
			coalesce(p.handed, false), coalesce(p.run_name, '')
		FROM (SELECT 1) one LEFT JOIN task_planning p ON p.task_id = $1`,
		task).Scan(&p.Request, &p.State, &p.PlanApproved, &p.Handed, &p.Run)
	return p, err
}

// planningOf reads task's planning in tx, nil for a task never planned.
func planningOf(ctx context.Context, tx pgx.Tx, task int64) (*PlanningRecord, error) {
	var p PlanningRecord
	err := tx.QueryRow(ctx, `SELECT request, state, reason, requested_at, updated_at, base_revision
		FROM task_planning WHERE task_id = $1`, task).
		Scan(&p.Request, &p.State, &p.Reason, &p.RequestedAt, &p.UpdatedAt, &p.BaseRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &p, err
}

// TaskPlanning is a task's planning record (PlanningRecord) with its
// Gordon id, as PlanningOf reads it for several tasks at once.
type TaskPlanning struct {
	Task int64
	PlanningRecord
}

// PlanningOf reads the planning activity of each of the Gordon task ids
// that has one (a task never planned has none), ordered by task id: the
// board's planning badge, in one read for every task its columns hold,
// unlike the single task's PlanOf.
func (s *Store) PlanningOf(ctx context.Context, ids []int64) ([]TaskPlanning, error) {
	rows, err := s.pool.Query(ctx, `SELECT task_id, request, state, reason, requested_at, updated_at, base_revision
		FROM task_planning WHERE task_id = ANY($1) ORDER BY task_id`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TaskPlanning, error) {
		var p TaskPlanning
		err := r.Scan(&p.Task, &p.Request, &p.State, &p.Reason, &p.RequestedAt, &p.UpdatedAt, &p.BaseRevision)
		return p, err
	})
}

// recordPlanning makes a decision's planning write (route.PlanningChange)
// in its transaction, once the decision acts: a new request replaces the
// task's row, waiting, on its Session, its base the plan's latest
// revision, with the owner's text; a plan run's makes its handed request
// planning under it; a planning Session's move links its request to the
// move-task action (linkPlanningMove); a
// supersede ends the open request (route.PlanningOpen, or c.From) for
// its reason. A refused plan run's failure (c.Failed) is made whatever
// the decision's outcome.
// The task row is locked first, as RecordPlanReply takes it: a reply
// being recorded is committed before the write, or sees it.
func recordPlanning(ctx context.Context, tx pgx.Tx, dec route.Decision) error {
	c := dec.Planning
	if c == nil || len(dec.Families) == 0 {
		return nil
	}
	acts := dec.Families[0].Outcome == route.Act || dec.Families[0].Outcome == route.Dispatch
	if !acts && !c.Failed {
		return nil
	}
	if err := lockTaskRow(ctx, tx, c.Task); err != nil {
		return err
	}
	switch {
	case c.Failed:
		return failPlanRun(ctx, tx, c.Task, c.Request, c.Reason)
	case c.Run != "":
		return markPlanRun(ctx, tx, c.Task, c.Request, c.Run)
	case c.Move != "":
		return linkPlanningMove(ctx, tx, c.Task, c.Request, c.Move)
	case c.Request != "":
		_, err := tx.Exec(ctx, `INSERT INTO task_planning (task_id, request, state, base_revision, text)
			VALUES ($1, $2, $3, coalesce((SELECT latest FROM task_plans WHERE task_id = $1), 0), $4)
			ON CONFLICT (task_id) DO UPDATE SET request = excluded.request, state = excluded.state,
				base_revision = excluded.base_revision, reason = '', requested_at = now(), updated_at = now(),
				handed = false, run_name = '', text = excluded.text, move_action = ''`,
			c.Task, c.Request, route.PlanningWaiting, c.Text)
		if err != nil {
			return fmt.Errorf("recording task %d's planning request: %w", c.Task, err)
		}
		return nil
	}
	if c.FromReason != "" {
		return relabelPlanning(ctx, tx, c.Task, c.From, c.FromReason, c.Reason)
	}
	return supersedePlanning(ctx, tx, c.Task, c.From, c.Reason)
}

// relabelPlanning moves task's planning request, when it is in one of
// from for reason from, to the superseded state for reason to: an
// approval of a kept plan ends the request's kept mark.
func relabelPlanning(ctx context.Context, tx pgx.Tx, task int64, from []string, fromReason, reason string) error {
	_, err := tx.Exec(ctx, `UPDATE task_planning SET state = $3, reason = $4, updated_at = now()
		WHERE task_id = $1 AND state = ANY($2) AND reason = $5`,
		task, from, route.PlanningSuperseded, reason, fromReason)
	if err != nil {
		return fmt.Errorf("relabelling task %d's planning %s: %w", task, reason, err)
	}
	return nil
}

// supersedePlanning ends task's open planning request (one of from,
// route.PlanningOpen when empty) for reason.
func supersedePlanning(ctx context.Context, tx pgx.Tx, task int64, from []string, reason string) error {
	if len(from) == 0 {
		from = route.PlanningOpen
	}
	_, err := setPlanning(ctx, tx, task, "", from, route.PlanningSuperseded, reason)
	return err
}

// setPlanning moves task's planning to state for reason when it is in
// one of from, and its request is request ("" for any), reporting
// whether it moved.
func setPlanning(ctx context.Context, tx pgx.Tx, task int64, request string, from []string,
	state, reason string) (bool, error) {
	tag, err := tx.Exec(ctx, `UPDATE task_planning SET state = $3, reason = $4, updated_at = now()
		WHERE task_id = $1 AND ($2 = '' OR request = $2) AND state = ANY($5)`, task, request, state, reason, from)
	if err != nil {
		return false, fmt.Errorf("setting task %d's planning %s: %w", task, state, err)
	}
	return tag.RowsAffected() > 0, nil
}

// PlanningPostable reports whether task's planning request request may
// still be posted to its Session: it is the task's latest and pending,
// and was not handed to a plan run.
func (s *Store) PlanningPostable(ctx context.Context, task int64, request string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM task_planning
		WHERE task_id = $1 AND request = $2 AND state = ANY($3) AND NOT handed)`,
		task, request, route.PlanningPending).Scan(&ok)
	return ok, err
}

// PlanningPending reports whether task's planning request request is
// still pending (waiting or planning), whether or not a plan run took it:
// a planning token's writes but propose_plan are refused otherwise.
func (s *Store) PlanningPending(ctx context.Context, task int64, request string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM task_planning
		WHERE task_id = $1 AND request = $2 AND state = ANY($3))`,
		task, request, route.PlanningPending).Scan(&ok)
	return ok, err
}

// MarkPlanning records that task's planning request request reached its
// Session: waiting becomes planning. Any other state is left.
func (s *Store) MarkPlanning(ctx context.Context, task int64, request string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := setPlanning(ctx, tx, task, request, []string{route.PlanningWaiting}, route.PlanningActive, "")
		return err
	})
}

// RecordPlanReply records a planning request's reply e (its key is
// recorded once, as RecordAskReply's, its delivery marked answered) and
// what it does to its task, in one transaction, the task row locked
// first. A current reply (its
// request the task's latest and pending, the task open, in the backlog,
// neither archived nor deleted) answers the request: plan_ready when a
// revision was proposed since it was made, needs_answer otherwise, or
// failed when its turn did not complete; an answer moves the task from
// the backlog to waiting on the owner (which notifies), a failure
// notifies the owner where the task stands. Any other reply is archived
// as superseded (SupersededDetail): no status change, no notification,
// and a request still pending (its task closed or started since) is
// superseded with it.
func (s *Store) RecordPlanReply(ctx context.Context, e TranscriptEntry, request string, completed bool) error {
	return s.recordPlanReply(ctx, e, request, completed, route.PlanningReasonTurnEnded)
}

// recordPlanReply is RecordPlanReply, a reply that did not complete
// failing its request for failReason.
func (s *Store) recordPlanReply(ctx context.Context, e TranscriptEntry, request string, completed bool,
	failReason string) error {
	e = withoutNUL(e)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockTaskRow(ctx, tx, e.TaskID); err != nil {
			return err
		}
		r, err := planReplyCurrent(ctx, tx, e.TaskID, request)
		if err != nil {
			return err
		}
		if !r.current {
			e.Detail = SupersededDetail
		}
		added, err := addKeyedEntry(ctx, tx, e)
		if err == nil {
			err = deleteAskDraft(ctx, tx, e.Key)
		}
		if err == nil {
			err = answerAskDelivery(ctx, tx, e.Key)
		}
		if err != nil || !added {
			return err
		}
		if !r.current {
			reason := route.PlanningReasonStarted
			if r.closed {
				reason = route.PlanningReasonClosed
			}
			_, err := setPlanning(ctx, tx, e.TaskID, request, route.PlanningPending, route.PlanningSuperseded, reason)
			return err
		}
		return answerPlanning(ctx, tx, e.TaskID, request, r.revised, completed, failReason)
	})
}

// planReply is where a planning request's reply stands: current
// (RecordPlanReply), a plan revision proposed since the request was made
// (revised), and its task closed, archived or deleted (closed).
type planReply struct{ current, revised, closed bool }

// planReplyCurrent reads where a reply to task's request stands.
func planReplyCurrent(ctx context.Context, tx pgx.Tx, task int64, request string) (planReply, error) {
	var r planReply
	err := tx.QueryRow(ctx, `SELECT p.request = $2 AND p.state = ANY($3) AND t.status = $4
			AND t.archived_at IS NULL AND t.deleted_at IS NULL,
			coalesce((SELECT latest FROM task_plans WHERE task_id = $1), 0) > p.base_revision,
			t.status IN ($5, $6) OR t.archived_at IS NOT NULL OR t.deleted_at IS NOT NULL
		FROM task_planning p JOIN tasks t ON t.id = p.task_id WHERE p.task_id = $1`,
		task, request, route.PlanningPending, string(StatusBacklog), string(StatusDone), string(StatusWontDo)).
		Scan(&r.current, &r.revised, &r.closed)
	if errors.Is(err, pgx.ErrNoRows) {
		return planReply{}, nil
	}
	return r, err
}

// answerPlanning settles task's current request request from its reply:
// failed for failReason when its turn did not complete (the owner notified, the task
// left in the backlog), else plan_ready (revised) or needs_answer, the
// task then waiting on the owner. A request no longer pending when its
// state is written (superseded meanwhile) changes nothing else.
func answerPlanning(ctx context.Context, tx pgx.Tx, task int64, request string, revised, completed bool,
	failReason string) error {
	if !completed {
		moved, err := setPlanning(ctx, tx, task, request, route.PlanningPending, route.PlanningFailed, failReason)
		if err != nil || !moved {
			return err
		}
		return notifyAnswer(ctx, tx, task, []TaskStatus{StatusBacklog})
	}
	state := route.PlanningNeedsAnswer
	if revised {
		state = route.PlanningReady
	}
	moved, err := setPlanning(ctx, tx, task, request, route.PlanningPending, state, "")
	if err != nil || !moved {
		return err
	}
	_, err = changeStatus(ctx, tx, route.Decision{StatusChange: &route.StatusChange{TaskID: task,
		Status: route.StatusWaitingOnYou, From: []string{route.StatusBacklog}}})
	return err
}

// settleFailedPlanning fails the planning request of a dead-lettered
// ask-session action u (its value <task>/<request>) while it is still
// pending: it never reached its Session (route.PlanningReasonUnavailable).
// The task stays where it is (the backlog): the owner may ask again. Any
// other action, a request no longer pending, or one handed to a plan run
// (whose run settles it), is left alone; an
// ordinary ask's value names no planning request, which changes nothing.
func settleFailedPlanning(ctx context.Context, tx pgx.Tx, u unmade) error {
	if action.Kind(u.Kind) != action.AskSession {
		return nil
	}
	id, request, ok := strings.Cut(u.Value, "/")
	task, err := strconv.ParseInt(id, 10, 64)
	if !ok || err != nil || request == "" {
		return nil
	}
	// The task row first, the order RecordPlanReply takes them in.
	if err := lockTaskRow(ctx, tx, task); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE task_planning SET state = $3, reason = $4, updated_at = now()
		WHERE task_id = $1 AND request = $2 AND state = ANY($5) AND NOT handed`,
		task, request, route.PlanningFailed, route.PlanningReasonUnavailable, route.PlanningPending)
	if err != nil {
		return fmt.Errorf("failing task %d's planning request: %w", task, err)
	}
	return nil
}

// pendingPlanRequest refuses a plan proposed for task's planning request
// request ("" for an ordinary ask's, never refused) once it is no longer
// pending (ErrPlanningSuperseded). The caller holds the task's plan
// head (lockPlanHead) first, as an approval takes it before the request.
func pendingPlanRequest(ctx context.Context, tx pgx.Tx, task int64, request string) error {
	if request == "" {
		return nil
	}
	var state string
	err := tx.QueryRow(ctx, `SELECT state FROM task_planning WHERE task_id = $1 AND request = $2 FOR SHARE`,
		task, request).Scan(&state)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrPlanningSuperseded
	case err != nil:
		return err
	case !slices.Contains(route.PlanningPending, state):
		return ErrPlanningSuperseded
	}
	return nil
}
