package mcp

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

// planningCreateArgs and planningRelationArgs are a planning token's
// create_task and set_relation that its request, while pending, takes.
const (
	planningCreateArgs   = `{"project":"dummy","title":"Prerequisite"}`
	planningRelationArgs = `{"kind":"blocked_by","other_task_id":8}`
)

// TestPlanningWritesRefusedOnceTheRequestEnded: a planning request no
// longer pending (cancelled, superseded, answered) files and relates
// nothing, as it proposes no plan.
func TestPlanningWritesRefusedOnceTheRequestEnded(t *testing.T) {
	f, plans, cmds := planningFixture(t)
	f.server.reads.Projects = func(name string) bool { return name == "dummy" }
	plans.ended = true
	want := fmt.Sprintf(errPlanningEnded, ownTask)
	for tool, args := range map[string]string{ToolCreateTask: planningCreateArgs, ToolSetRelation: planningRelationArgs} {
		if got := f.callError(tool, args); got != want {
			t.Errorf("%s: %q, want %q", tool, got, want)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
	if !slices.Contains(f.observed, ToolCreateTask+"/"+ResultRefused) {
		t.Errorf("observed %v, want create_task refused", f.observed)
	}
}

// TestPlanningWritesUnavailableWithoutTheRequestsState: a failed read of
// the request's state, or no plan store, writes nothing.
func TestPlanningWritesUnavailableWithoutTheRequestsState(t *testing.T) {
	f, plans, cmds := planningFixture(t)
	f.server.reads.Projects = func(name string) bool { return name == "dummy" }
	plans.pendErr = errors.New("down")
	if got, want := f.callError(ToolCreateTask, planningCreateArgs), "task planning unavailable, retry later"; got != want {
		t.Errorf("failed read: %q, want %q", got, want)
	}
	f.server.reads.Plans = nil
	if got, want := f.callError(ToolSetRelation, planningRelationArgs), "planning writes unavailable here"; got != want {
		t.Errorf("no plan store: %q, want %q", got, want)
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
}

// TestPlanningRelationOnlyAddsItsTasksBlockers: a planning token's
// set_relation adds blocked_by or blocking from its own task, task_id
// omitted or its own; a removal, another task's relation or another kind
// is refused, nothing queued.
func TestPlanningRelationOnlyAddsItsTasksBlockers(t *testing.T) {
	f, _, cmds := planningFixture(t)
	want := fmt.Sprintf(errPlanningRelation, ownTask)
	for _, args := range []string{
		`{"kind":"blocked_by","other_task_id":8,"remove":true}`,
		`{"kind":"blocked_by","other_task_id":9,"task_id":8}`,
		`{"kind":"related","other_task_id":8}`,
		`{"kind":"parent","other_task_id":8}`,
		`{"kind":"subtask","other_task_id":8}`,
	} {
		if got := f.callError(ToolSetRelation, args); got != want {
			t.Errorf("%s: %q, want %q", args, got, want)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Fatalf("refused relations queued %+v", cmds.accepted)
	}
	for _, args := range []string{`{"kind":"blocking","other_task_id":8,"request_id":"a"}`,
		`{"kind":"blocked_by","other_task_id":8,"task_id":7,"request_id":"b"}`} {
		if a := accepted(t, f.call(ToolSetRelation, args)); a.TaskID != ownTask {
			t.Errorf("%s: answer %+v", args, a)
		}
	}
}

// TestPlanningRelationOnlyToARelatedTask: a planning token relates its
// task only to a task Gordon already relates to it (the one its
// create_task filed, once created), never to any other task; a failed
// relations read queues nothing.
func TestPlanningRelationOnlyToARelatedTask(t *testing.T) {
	f, _, cmds := planningFixture(t)
	if got, want := f.callError(ToolSetRelation, `{"kind":"blocked_by","other_task_id":11}`),
		fmt.Sprintf(errPlanningUnrelated, 11); got != want {
		t.Errorf("unrelated task: %q, want %q", got, want)
	}
	f.store.relErr = errors.New("down")
	if got, want := f.callError(ToolSetRelation, planningRelationArgs), "task relations unavailable, retry later"; got != want {
		t.Errorf("failed read: %q, want %q", got, want)
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
}
