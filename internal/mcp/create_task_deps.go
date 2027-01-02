package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// taskRef is one item of create_task's blocked_by or blocking: a Gordon
// task id, or the request_id of an earlier create_task of the same
// filer, whose task may not exist yet.
type taskRef struct {
	ID      int64
	Request string
	// Quoted marks an item sent as a string, so an empty one reads as
	// an empty request_id, not as task 0.
	Quoted bool
}

// errRefType refuses an item of blocked_by or blocking that is neither
// an integer nor a string.
var errRefType = errors.New("blocked_by and blocking take Gordon task ids (integers) and request_ids (strings)")

// UnmarshalJSON reads an integer or a string (checkRefs checks them).
func (r *taskRef) UnmarshalJSON(raw []byte) error {
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte(`"`)) {
		r.Quoted = true
		return json.Unmarshal(raw, &r.Request)
	}
	if json.Unmarshal(raw, &r.ID) != nil {
		return errRefType
	}
	return nil
}

// String is how an error names the reference.
func (r taskRef) String() string {
	if r.Quoted {
		return fmt.Sprintf("request_id %q", r.Request)
	}
	return fmt.Sprintf("task %d", r.ID)
}

// MaxCreateTaskRefs bounds blocked_by and blocking together: a new task
// takes at most event.MaxNewTaskRelations relations, one of them its
// relation to the caller's task.
const MaxCreateTaskRefs = event.MaxNewTaskRelations - 1

// taskRefsProperty is create_task's blocked_by or blocking, described by
// how the new task stands to the tasks it lists.
func taskRefsProperty(how string) map[string]any {
	return map[string]any{"type": "array", "maxItems": MaxCreateTaskRefs, "uniqueItems": true,
		"description": "Tasks the new task " + how + ": Gordon task ids, or the request_id of an earlier " +
			"create_task call of yours (this turn's included), whose task Gordon relates once it is created. " +
			"The relation is recorded with the task, so nothing can start it before. blocked_by and blocking " +
			"together list at most " + strconv.Itoa(MaxCreateTaskRefs) + " items.",
		"items": map[string]any{"anyOf": []any{
			map[string]any{"type": "integer", "minimum": 1},
			map[string]any{"type": "string", "maxLength": MaxRequestIDLength, "pattern": event.CommandKeyPattern},
		}}}
}

// Refusals of create_task's blocked_by and blocking.
const (
	errRefTooMany = "blocked_by and blocking list %d items together: at most %d"
	errRefShape   = "%s in %s: want a positive Gordon task id or a request_id of 1 to %d characters of A-Z a-z 0-9 . _ : ~ -"
	errRefTwice   = "%s is listed twice in blocked_by and blocking"
	errRefOwnTask = "task %d is your task: relation says how the new task stands to it"
	errRefOwnCall = "request_id %q is this call's own: a task cannot wait for itself"
	errRefUnknown = "no create_task of yours has request_id %q"
	errRefDropped = "create_task request_id %q made no task (%s): file it again, or leave it out"
)

// refList is one of create_task's lists and the kind it relates by.
type refList struct {
	name string
	kind event.RelationKind
	refs []taskRef
}

// lists are a's blocked_by and blocking, in that order.
func (a createTaskArgs) lists() []refList {
	return []refList{{"blocked_by", event.RelationBlockedBy, a.BlockedBy},
		{"blocking", event.RelationBlocking, a.Blocking}}
}

// checkRefs checks the shape of a's lists: at most MaxCreateTaskRefs
// items together (checked first, so no item is read past it), each a
// positive id or a valid request_id, none twice across both lists, none
// this call's own request_id.
func (a createTaskArgs) checkRefs() *toolError {
	if n := len(a.BlockedBy) + len(a.Blocking); n > MaxCreateTaskRefs {
		return invalid(errRefTooMany, n, MaxCreateTaskRefs)
	}
	var seen []taskRef
	for _, l := range a.lists() {
		for _, r := range l.refs {
			switch {
			case !r.Quoted && r.ID <= 0, r.Quoted && !validRequestID(r.Request):
				return invalid(errRefShape, r, l.name, MaxRequestIDLength)
			case slices.Contains(seen, r):
				return invalid(errRefTwice, r)
			case r.Quoted && r.Request == a.RequestID:
				return invalid(errRefOwnCall, r.Request)
			}
			seen = append(seen, r)
		}
	}
	return nil
}

// hasDependency reports a call that relates the new task by a blocker:
// relation blocked_by or blocking, or a blocked_by or blocking list.
func (a createTaskArgs) hasDependency() bool {
	return a.Relation == event.RelationBlockedBy || a.Relation == event.RelationBlocking ||
		len(a.BlockedBy) > 0 || len(a.Blocking) > 0
}

// deps are create_task's resolved lists. refusal is the first item the
// call may not name (unreachable, unknown, or made no task): it is
// answered only when the call is not a replay of one stored before
// (refuseUnlessStored), whose answer stands whatever became of its items.
type deps struct {
	rels    []event.CommandRelation
	reqs    []event.CommandRequestRelation
	refusal *toolError
}

// dependencies resolves a's lists for the agents of task own (nil: a
// workstation agent's call without task_id, filed under tasklessFiler)
// filing in project: each Gordon id to a relation, and each request_id
// to the earlier create_task it names (in project when none is stored).
// An unavailable read fails the call at once.
func (s *Server) dependencies(ctx context.Context, own *scoped, filer int64, project string,
	a createTaskArgs) (deps, *toolError) {
	var d deps
	keep := func(terr *toolError) {
		if d.refusal == nil {
			d.refusal = terr
		}
	}
	for _, l := range a.lists() {
		for _, r := range l.refs {
			var terr *toolError
			if r.Quoted {
				var p string
				if p, terr = s.filedRequest(ctx, filer, project, r.Request); p == "" {
					p = project
				}
				d.reqs = append(d.reqs, event.CommandRequestRelation{Kind: l.kind, Project: p,
					Key: store.AgentFiledTaskKey(ToolCreateTask, filer, r.Request)})
			} else {
				terr = s.reachable(ctx, own, r.ID)
				d.rels = append(d.rels, event.CommandRelation{Kind: l.kind, Other: r.ID})
			}
			switch {
			case terr == nil:
			case terr.result == ResultRefused || terr.result == ResultNotFound:
				keep(terr)
			default:
				return deps{}, terr
			}
		}
	}
	return d, nil
}

// refuseUnlessStored is d's refusal, unless the create_task of filer
// under request id id is stored in project already: its replay answers
// as a duplicate. nil when d has no refusal.
func (s *Server) refuseUnlessStored(ctx context.Context, d deps, filer int64, project, id string) *toolError {
	if d.refusal == nil || id == "" || s.reads.Requests == nil {
		return d.refusal
	}
	key := event.ProjectCommandKey(project, store.AgentFiledTaskKey(ToolCreateTask, filer, id))
	_, ok, err := s.reads.Requests.CommandProgress(ctx, []string{key})
	switch {
	case err != nil:
		return s.unavailable("request status", err)
	case ok:
		return nil
	}
	return d.refusal
}

// reachable is nil when the token may relate a new task to Gordon task
// id: any existing task for an ask or a workstation call without task_id,
// a task already related to the asked one for a planning request
// (planningRelated, as its set_relation), and for any other token a task
// of its task's project or related to it (relatable).
func (s *Server) reachable(ctx context.Context, own *scoped, id int64) *toolError {
	switch {
	case own != nil && id == own.ID:
		return invalid(errRefOwnTask, id)
	case own != nil && planOf(ctx) != "":
		return s.planningRelated(ctx, own.ID, id)
	case own == nil || readsAnyTask(ctx):
		_, terr := s.anyTask(ctx, id)
		return terr
	}
	_, terr := s.relatable(ctx, *own, id)
	return terr
}

// filedRequest is the project of the create_task the agents of task
// filer stored under request id id: searched in project, then in every
// configured project (Reads.ProjectNames), the first stored answering.
// One Gordon decided not to make, or gave up making, is refused, with
// its project: the task it names will never exist.
func (s *Server) filedRequest(ctx context.Context, filer int64, project, id string) (string, *toolError) {
	if s.reads.Requests == nil {
		return "", fail(ResultUnavailable, "request status unavailable here")
	}
	key := store.AgentFiledTaskKey(ToolCreateTask, filer, id)
	projects := append([]string{project}, s.reads.ProjectNames...)
	keys := make([]string, 0, len(projects))
	for _, p := range projects {
		keys = append(keys, event.ProjectCommandKey(p, key))
	}
	p, ok, err := s.reads.Requests.CommandProgress(ctx, keys)
	switch {
	case err != nil:
		return "", s.unavailable("request status", err)
	case !ok:
		return "", fail(ResultNotFound, errRefUnknown, id)
	}
	switch status, reason := requestState(p); status {
	case RequestRefused, RequestUnchanged, RequestFailed:
		return commandProject(p.DeliveryKey, key),
			fail(ResultRefused, errRefDropped, id, strings.TrimSpace(status+" "+reason))
	}
	return commandProject(p.DeliveryKey, key), nil
}

// commandProject is the project of a create-task's delivery key
// (event.ProjectCommandKey) under command key key.
func commandProject(deliveryKey, key string) string {
	prefix := strings.TrimSuffix(event.ProjectCommandKey("", ""), "/")
	return strings.TrimSuffix(strings.TrimPrefix(deliveryKey, prefix), "/"+key)
}
