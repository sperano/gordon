package mcp

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// relationTool is the set_relation tools/list gives a fixture's token.
func relationTool(t *testing.T, f *fixture) tool {
	t.Helper()
	var got struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal(f.rpc("tools/list", "").Result, &got); err != nil {
		t.Fatal(err)
	}
	return toolNamed(got.Tools, ToolSetRelation)
}

// TestSetRelationTaskIDIsAnAsksOnly: an ask token's set_relation takes
// task_id; a task token's does not list it.
func TestSetRelationTaskIDIsAnAsksOnly(t *testing.T) {
	ask, _ := withAskCommands(t)
	props := relationTool(t, ask).InputSchema["properties"].(map[string]any)
	id, _ := props["task_id"].(map[string]any)
	if id["type"] != "integer" || id["description"] != askRelationTaskID["description"] {
		t.Errorf("ask task_id %v", props["task_id"])
	}
	run, _ := withCommands(t)
	if _, ok := relationTool(t, run).InputSchema["properties"].(map[string]any)["task_id"]; ok {
		t.Errorf("a task token lists task_id")
	}
}

// TestAskRelatesTwoRelatedTasks: from a task related to the asked one
// (its subtask 9) to another (its parent 8, or the asked task itself),
// the command is queued on the task it starts from, each blocker read
// for a cycle first.
func TestAskRelatesTwoRelatedTasks(t *testing.T) {
	cases := []struct {
		args    string
		want    event.CommandRelation
		answer  int64
		reached []string
	}{
		{`{"task_id":9,"kind":"blocked_by","other_task_id":8}`,
			event.CommandRelation{Kind: event.RelationBlockedBy, Other: 2074}, 9, []string{"blocked_by 2074 2108"}},
		{`{"task_id":9,"kind":"blocking","other_task_id":8}`,
			event.CommandRelation{Kind: event.RelationBlocking, Other: 2074}, 9, []string{"blocked_by 2108 2074"}},
		{`{"task_id":8,"kind":"blocked_by","other_task_id":7}`,
			event.CommandRelation{Kind: event.RelationBlockedBy, Other: ownTask}, 8, []string{"blocked_by 2080 2074"}},
		{`{"task_id":9,"kind":"blocked_by","other_task_id":8,"remove":true}`,
			event.CommandRelation{Kind: event.RelationBlockedBy, Other: 2074, Remove: true}, 9, nil},
		{`{"task_id":9,"kind":"related","other_task_id":8}`,
			event.CommandRelation{Kind: event.RelationRelated, Other: 2074}, 9, nil},
	}
	for _, c := range cases {
		t.Run(c.args, func(t *testing.T) {
			f, cmds := withAskCommands(t)
			a := accepted(t, f.call(ToolSetRelation, c.args))
			if a != (Accepted{TaskID: c.answer, RequestID: "r1", Note: acceptedNote}) {
				t.Errorf("answer %+v", a)
			}
			from := map[int64]int64{9: 2108, 8: 2074}[c.answer]
			want := []event.Command{{Key: "mcp-set_relation-r1", Task: from, Name: event.CommandSetRelation,
				Relation: &c.want}}
			if !reflect.DeepEqual(cmds.accepted, want) {
				t.Errorf("commands %+v, want %+v", cmds.accepted, want)
			}
			if !reflect.DeepEqual(f.store.reached, c.reached) {
				t.Errorf("cycle reads %v, want %v", f.store.reached, c.reached)
			}
		})
	}
}

// TestAskRelationRequestID: the same request_id from a related task is
// one request, its duplicate answered as such.
func TestAskRelationRequestID(t *testing.T) {
	f, cmds := withAskCommands(t)
	args := `{"task_id":9,"kind":"blocked_by","other_task_id":8,"request_id":"rel-1"}`
	first, again := accepted(t, f.call(ToolSetRelation, args)), accepted(t, f.call(ToolSetRelation, args))
	if first.Duplicate || !again.Duplicate || again.RequestID != "rel-1" || len(cmds.accepted) != 1 {
		t.Fatalf("first %+v, again %+v, commands %+v", first, again, cmds.accepted)
	}
}

// TestAskRelatesAnyTasks: an ask relates any two existing tasks, from
// the asked task or from the task task_id names, whatever their project
// or relations; a missing task at either end is refused as not found and
// nothing is queued for it.
func TestAskRelatesAnyTasks(t *testing.T) {
	f, cmds := withAskCommands(t)
	f.store.rows[2500] = gordonRow{40, store.TaskRow{Project: "hollingsworth", Title: "Triage"}}
	for _, args := range []string{
		`{"kind":"related","other_task_id":40}`,
		`{"task_id":11,"kind":"blocked_by","other_task_id":10}`,
	} {
		accepted(t, f.call(ToolSetRelation, args))
	}
	want := []event.Command{
		{Key: "mcp-set_relation-r1", Task: ownTask, Name: event.CommandSetRelation,
			Relation: &event.CommandRelation{Kind: event.RelationRelated, Other: 2500}},
		{Key: "mcp-set_relation-r2", Task: 2300, Name: event.CommandSetRelation,
			Relation: &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 2200}},
	}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Fatalf("commands %+v, want %+v", cmds.accepted, want)
	}
	for _, args := range []string{
		`{"task_id":999,"kind":"blocked_by","other_task_id":8}`,
		`{"task_id":9,"kind":"blocked_by","other_task_id":999}`,
	} {
		if msg := f.callError(ToolSetRelation, args); msg != "task 999 not found" {
			t.Errorf("%s: %q, want task 999 not found", args, msg)
		}
	}
	if len(cmds.accepted) != len(want) {
		t.Errorf("queued %+v", cmds.accepted)
	}
}

// TestAskRelationRefusesBadArguments: a self-relation and a negative
// task_id are invalid params.
func TestAskRelationRefusesBadArguments(t *testing.T) {
	f, cmds := withAskCommands(t)
	for args, want := range map[string]string{
		`{"task_id":9,"kind":"related","other_task_id":9}`:  "a task cannot relate to itself",
		`{"task_id":7,"kind":"related","other_task_id":7}`:  "a task cannot relate to itself",
		`{"task_id":-1,"kind":"related","other_task_id":8}`: "task_id must be a Gordon task id, 0 or omitted for your task",
	} {
		a := f.rpc("tools/call", `{"name":"set_relation","arguments":`+args+`}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != want {
			t.Errorf("%s: error %+v, want %q", args, a.Error, want)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("queued %+v", cmds.accepted)
	}
}

// TestTaskTokenRelatesItsOwnTaskOnly: a run's token naming another
// task_id is refused; naming its own is today's call.
func TestTaskTokenRelatesItsOwnTaskOnly(t *testing.T) {
	f, cmds := withCommands(t)
	if msg := f.callError(ToolSetRelation, `{"task_id":9,"kind":"blocked_by","other_task_id":8}`); msg != errOwnRelationOnly {
		t.Errorf("other task_id: %q", msg)
	}
	accepted(t, f.call(ToolSetRelation, `{"task_id":7,"kind":"blocked_by","other_task_id":8}`))
	want := []event.Command{{Key: "mcp-set_relation-r1", Task: ownTask, Name: event.CommandSetRelation,
		Relation: &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 2074}}}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Errorf("commands %+v, want %+v", cmds.accepted, want)
	}
	if want := []string{"set_relation/refused", "set_relation/ok"}; !reflect.DeepEqual(f.observed, want) {
		t.Errorf("observed %v, want %v", f.observed, want)
	}
}

// TestSetRelationRefusesACycle: a blocker or a parent whose stored
// relations already lead back is refused, for an ask's call between two
// related tasks and for a run's on its own task alike.
func TestSetRelationRefusesACycle(t *testing.T) {
	cycles := map[store.RelationKind]map[[2]int64]bool{
		store.RelationBlockedBy: {{2074, 2108}: true},
		// The own task's parent is 8 already: 8 as its subtask closes a cycle.
		store.RelationParent: {{ownTask, 2074}: true},
	}
	ask, askCmds := withAskCommands(t)
	ask.store.reaches = cycles
	if msg := ask.callError(ToolSetRelation, `{"task_id":9,"kind":"blocked_by","other_task_id":8}`); msg != "task 9 blocked_by task 8 would close a cycle of blocked_by relations" {
		t.Errorf("ask blocker: %q", msg)
	}
	run, runCmds := withCommands(t)
	run.store.reaches = cycles
	if msg := run.callError(ToolSetRelation, `{"kind":"subtask","other_task_id":8}`); msg != "task 7 subtask task 8 would close a cycle of parent relations" {
		t.Errorf("run subtask: %q", msg)
	}
	if len(askCmds.accepted)+len(runCmds.accepted) != 0 {
		t.Errorf("queued %+v %+v", askCmds.accepted, runCmds.accepted)
	}
}

// TestSetRelationCycleReadFails: without the relations read, nothing is
// queued.
func TestSetRelationCycleReadFails(t *testing.T) {
	f, cmds := withAskCommands(t)
	f.store.reachErr = errors.New("db down")
	if msg := f.callError(ToolSetRelation, `{"task_id":9,"kind":"parent","other_task_id":8}`); msg != "task relations unavailable, retry later" {
		t.Errorf("message %q", msg)
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("queued %+v", cmds.accepted)
	}
}

// TestAskRelationRowReadFails: the other task's row read failing is
// unavailable, not a refusal.
func TestAskRelationRowReadFails(t *testing.T) {
	f, _ := withAskCommands(t)
	f.store.idErr = map[int64]error{8: errors.New("db down")}
	if msg := f.callError(ToolSetRelation, `{"task_id":9,"kind":"related","other_task_id":8}`); !strings.HasPrefix(msg, "task row unavailable") {
		t.Errorf("message %q", msg)
	}
}
