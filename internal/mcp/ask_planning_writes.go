package mcp

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// errPlanningEnded refuses a planning token's create_task and
// set_relation once its request is no longer pending, as propose_plan is
// (errPlanSuperseded): a superseded request's token files nothing.
const errPlanningEnded = "task %d's planning request is no longer pending (cancelled, superseded, answered or " +
	"closed): it files and relates no task"

// errPlanningRelation refuses a planning token's set_relation that is
// not an added blocker of its own task; errPlanningUnrelated, one to a
// task not yet related to it.
const (
	errPlanningRelation = "a planning request only adds a blocked_by or blocking relation from its own task " +
		"(task_id omitted or %d); the owner removes or changes the others"
	errPlanningUnrelated = "a planning request relates its task only to a task already related to it, as one " +
		"create_task filed is once list_relations shows it: task %d is not"
)

// planningRelationKinds are the relations a planning token adds: a
// prerequisite the owner asks for blocks the planned task, or the reverse.
// create_task already relates the task it files (related).
var planningRelationKinds = []event.RelationKind{event.RelationBlockedBy, event.RelationBlocking}

// planningWrite is run for a planning token only while its request is
// pending (PlanWriter.PlanningPending), unavailable without a plan store.
func (s *Server) planningWrite(run runner) runner {
	return func(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
		if s.reads.Plans == nil {
			return nil, fail(ResultUnavailable, "planning writes unavailable here")
		}
		pending, err := s.reads.Plans.PlanningPending(ctx, task, planOf(ctx))
		if err != nil {
			return nil, s.unavailable("task planning", err)
		}
		if !pending {
			return nil, fail(ResultRefused, errPlanningEnded, task)
		}
		return run(ctx, task, raw)
	}
}

// planningRelation is set_relation run for a planning token: added
// (never removed), from its own task, of planningRelationKinds only, to a
// task already related to it (planningRelated): the task its create_task
// filed, or one the owner related, never any other task.
func (s *Server) planningRelation(run runner) runner {
	return func(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
		var a relationArgs
		if err := decodeArgs(raw, &a); err != nil {
			return nil, err
		}
		if (a.TaskID != 0 && a.TaskID != task) || a.Remove || !slices.Contains(planningRelationKinds, a.Kind) {
			return nil, fail(ResultRefused, errPlanningRelation, task)
		}
		if terr := s.planningRelated(ctx, task, a.Other); terr != nil {
			return nil, terr
		}
		return run(ctx, task, raw)
	}
}

// planningRelated refuses other unless Gordon's stored relations relate
// it to task already.
func (s *Server) planningRelated(ctx context.Context, task, other int64) *toolError {
	related, err := s.reads.Store.TaskRelationsOf(ctx, task)
	if err != nil {
		return s.unavailable("task relations", err)
	}
	if !slices.ContainsFunc(related, func(r store.RelatedTask) bool { return r.ID == other }) {
		return fail(ResultRefused, errPlanningUnrelated, other)
	}
	return nil
}
