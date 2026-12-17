package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// errOwnRelationOnly refuses a task_id naming another task from a token
// that is no ask's: a run or a reviewer relates its own task only.
const errOwnRelationOnly = "only an ask relates a task other than yours: omit task_id"

// errRelationCycle refuses a parent or a blocker that closes a cycle, as
// the worker would (route.ReasonRelationCycle).
const errRelationCycle = "task %d %s task %d would close a cycle of %s relations"

// askRelationTaskID is set_relation's task_id property, an ask token's
// only (askSetRelationTool).
var askRelationTaskID = map[string]any{"type": "integer", "minimum": 0, "description": "Gordon task id of the " +
	"task the relation starts from; 0 or omitted: your task. Must be your task or directly related to it; the " +
	"other task then must be too."}

// askSetRelationTool is set_relation as an ask token lists it: with
// task_id, so an ask relates two tasks of its scope.
var askSetRelationTool = func() tool {
	t := writeTools[slices.IndexFunc(writeTools, func(t tool) bool { return t.Name == ToolSetRelation })]
	t.Description = "Relate a task to another task, or remove that relation. Without task_id the relation " +
		"starts from your task, and the other task must be in your task's project or already related to it; " +
		"with task_id it starts from that task, and both must be your task or directly related to it."
	t.InputSchema = maps.Clone(t.InputSchema)
	props := maps.Clone(t.InputSchema["properties"].(map[string]any))
	props["task_id"] = askRelationTaskID
	props["kind"] = map[string]any{"type": "string", "enum": event.RelationKinds,
		"description": "How the task stands to the other: its parent, subtask, blocked_by, blocking, related."}
	t.InputSchema["properties"] = props
	return t
}()

type relationArgs struct {
	writeArgs
	TaskID int64              `json:"task_id"`
	Kind   event.RelationKind `json:"kind"`
	Other  int64              `json:"other_task_id"`
	Remove bool               `json:"remove"`
}

func (a relationArgs) check() *toolError {
	if a.TaskID < 0 {
		return invalid("task_id must be a Gordon task id, 0 or omitted for your task")
	}
	if a.Other <= 0 {
		return invalid("other_task_id must be a positive Gordon task id")
	}
	return a.writeArgs.check()
}

// setRelation relates the token's task to a task of its project or one
// already related to it: an agent cannot reach, and then read, any other
// task through a relation it sets. A task_id naming another task is an
// ask's only (askSetRelation).
func (s *Server) setRelation(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
	var a relationArgs
	t, err := s.own(ctx, task, raw, &a)
	if err != nil {
		return nil, err
	}
	if a.TaskID != 0 && a.TaskID != t.ID {
		return nil, fail(ResultRefused, errOwnRelationOnly)
	}
	other, terr := s.relatable(ctx, t, a.Other)
	if terr != nil {
		return nil, terr
	}
	return s.sendRelation(ctx, t, other, a)
}

// askSetRelation is set_relation for an ask token: from the asked task
// as a task token's, or, with task_id, from a task directly related to
// it to another task in the same scope (the asked task or one directly
// related to it), so an ask relates two of the tasks it reads.
func (s *Server) askSetRelation(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
	var a relationArgs
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	if err := a.check(); err != nil {
		return nil, err
	}
	t, terr := s.target(ctx, task, a.TaskID)
	if terr != nil {
		return nil, terr
	}
	var other store.TaskRow
	if t.Scope == nil {
		other, terr = s.relatable(ctx, t, a.Other)
	} else {
		other, terr = s.inScope(ctx, t, a.Other)
	}
	if terr != nil {
		return nil, terr
	}
	return s.sendRelation(ctx, t, other, a)
}

// inScope is the row of Gordon task id when it is in related task t's
// scope (the token's task or a task directly related to it) and is not
// t itself. Any other task is refused the same whether or not it exists.
func (s *Server) inScope(ctx context.Context, t scoped, id int64) (store.TaskRow, *toolError) {
	if id == t.ID {
		return store.TaskRow{}, invalid("a task cannot relate to itself")
	}
	if !t.within(id) {
		return store.TaskRow{}, fail(ResultRefused, "task %d is neither your task nor directly related to it", id)
	}
	row, err := s.reads.Store.TaskByID(ctx, id)
	if err != nil {
		return store.TaskRow{}, s.unavailable("task row", err)
	}
	return row, nil
}

// sendRelation queues the set-relation of a on task t to the other task,
// unless it adds a parent or a blocker closing a cycle (an unknown kind
// adds no edge: send refuses it as malformed).
func (s *Server) sendRelation(ctx context.Context, t scoped, other store.TaskRow, a relationArgs) (any, *toolError) {
	c := event.Command{Name: event.CommandSetRelation, Task: t.Row.Key,
		Relation: &event.CommandRelation{Kind: a.Kind, Other: other.Key, Remove: a.Remove}}
	if terr := s.refuseCycle(ctx, t.ID, a, c); terr != nil {
		return nil, terr
	}
	return s.send(ctx, ToolSetRelation, t, a.writeArgs, c)
}

// refuseCycle refuses set-relation c (of call a, from Gordon task from)
// when the parent or blocker it adds closes a cycle: Gordon's stored
// relations of its kind already lead from its end back to its start.
// The worker refuses it too (route.ReasonRelationCycle), but an agent's
// command gets no notice, so the call answers it at once.
func (s *Server) refuseCycle(ctx context.Context, from int64, a relationArgs, c event.Command) *toolError {
	edge, ok := route.RelationEdge(c)
	if !ok {
		return nil
	}
	cycle, err := s.reads.Store.RelationReaches(ctx, store.RelationKind(edge.Kind), edge.To, edge.From)
	if err != nil {
		return s.unavailable("task relations", err)
	}
	if cycle {
		return fail(ResultRefused, errRelationCycle, from, a.Kind, a.Other, edge.Kind)
	}
	return nil
}

// relatable is the row of Gordon task id when the token's task t may
// relate to it: in t's project, or already related to t. Any other task
// is refused the same whether or not it exists.
func (s *Server) relatable(ctx context.Context, t scoped, id int64) (store.TaskRow, *toolError) {
	refused := fail(ResultRefused, "task %d is neither in your task's project nor related to it", id)
	if id == t.ID {
		return store.TaskRow{}, invalid("a task cannot relate to itself")
	}
	row, err := s.reads.Store.TaskByID(ctx, id)
	switch {
	case errors.Is(err, store.ErrNoTask):
		return store.TaskRow{}, refused
	case err != nil:
		return store.TaskRow{}, s.unavailable("task row", err)
	case row.Project == t.Row.Project:
		return row, nil
	}
	related, err := s.reads.Store.TaskRelationsOf(ctx, t.ID)
	if err != nil {
		return store.TaskRow{}, s.unavailable("task relations", err)
	}
	for _, r := range related {
		if r.ID == id {
			return row, nil
		}
	}
	return store.TaskRow{}, refused
}
