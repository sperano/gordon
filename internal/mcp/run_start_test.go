package mcp

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// filedRow is Gordon task 13, a standalone task the own task's run filed
// (create_task): related to the own task.
var filedRow = store.TaskRow{ID: 13, Project: "gordon", Title: "Follow-up", Status: store.StatusBacklog,
	Mode: store.ModeDo}

// runStartFixture is the fixture with an inbox, its task token a run's,
// and task 13 filed by that run.
func runStartFixture(t *testing.T) (*fixture, *fakeCommands) {
	t.Helper()
	f, cmds := withCommands(t)
	f.store.rows[13] = filedRow
	f.store.relations[ownTask] = append(f.store.relations[ownTask],
		store.RelatedTask{Kind: store.RelatedRelated, ID: 13, Row: filedRow})
	return f, cmds
}

// TestRunStartTaskStartsATaskItFiled: a run's start_task stores the
// owner's Start on the task it filed (or its subtask), as an ask's row
// recorded under the run's agent (the own task's), with the given agent
// and request id.
func TestRunStartTaskStartsATaskItFiled(t *testing.T) {
	f, cmds := runStartFixture(t)
	a := accepted(t, f.call(ToolStartTask, `{"task_id":13,"agent":"codex","request_id":"go"}`))
	if a != (Accepted{TaskID: 13, RequestID: "go", Note: acceptedNote}) {
		t.Errorf("answer %+v", a)
	}
	accepted(t, f.call(ToolStartTask, `{"task_id":9}`))
	want := []event.Command{
		{Key: "mcp-ask-start_task-go", Task: 13, Name: event.CommandStart, Agent: "codex"},
		{Key: "mcp-ask-start_task-r1", Task: 9, Name: event.CommandStart},
	}
	if !reflect.DeepEqual(cmds.accepted, want) || !reflect.DeepEqual(cmds.askers, []string{"claude-opus", "claude-opus"}) {
		t.Errorf("commands %+v by %v, want %+v by claude-opus", cmds.accepted, cmds.askers, want)
	}
}

// TestRunStartTaskNamesAnUnnamedAgent: a run whose task names no agent
// is recorded as notice.UnnamedAgent, never as the owner.
func TestRunStartTaskNamesAnUnnamedAgent(t *testing.T) {
	f, cmds := runStartFixture(t)
	own := ownRow
	own.Agent = ""
	f.store.rows[ownTask] = own
	accepted(t, f.call(ToolStartTask, `{"task_id":13}`))
	if !reflect.DeepEqual(cmds.askers, []string{"agent"}) {
		t.Errorf("askers %v, want [agent]", cmds.askers)
	}
}

// TestRunStartTaskRefusals: a run never starts its own task, a task
// outside its scope (two relations away, or unrelated), nor an archived
// one; it needs a task_id; each refusal stores nothing.
func TestRunStartTaskRefusals(t *testing.T) {
	f, cmds := runStartFixture(t)
	f.store.archived = map[int64]bool{13: true}
	for _, c := range []struct{ args, want string }{
		{`{"task_id":7}`, errStartOwnTask},
		{`{"task_id":11}`, "task 11 is neither your task nor directly related to it"},
		{`{"task_id":12}`, "task 12 is neither your task nor directly related to it"},
		{`{"task_id":13}`, "task 13 is archived (read-only): Gordon refuses every command on it but a cancel of a " +
			"run still live and a go or no-go on its agent's subtasks that starts nothing (task-archived)"},
	} {
		if got := f.callError(ToolStartTask, c.args); got != c.want {
			t.Errorf("%s: %q, want %q", c.args, got, c.want)
		}
	}
	for args, want := range map[string]string{
		`{}`:                               "task_id is required: the Gordon id of the task to start",
		`{"task_id":0}`:                    "task_id is required: the Gordon id of the task to start",
		`{"task_id":9,"request_id":"a b"}`: "request_id must be 1 to 64 characters of A-Z a-z 0-9 . _ : ~ -",
		`{"task_id":9,"text":"go"}`:        `invalid arguments: json: unknown field "text"`,
	} {
		a := f.rpc("tools/call", `{"name":"start_task","arguments":`+args+`}`)
		if a.Error == nil || a.Error.Message != want {
			t.Errorf("%s: %+v, want %q", args, a.Error, want)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
}

// TestRunStartTaskOwnRow: a run's task without a Gordon row yet is not
// found, and a failed read of it unavailable, before any scope read.
func TestRunStartTaskOwnRow(t *testing.T) {
	f, cmds := runStartFixture(t)
	f.store.idErr = map[int64]error{ownTask: errors.New("boom")}
	if got, want := f.callError(ToolStartTask, `{"task_id":13}`), "task row unavailable, retry later"; got != want {
		t.Errorf("failed read: %q, want %q", got, want)
	}
	delete(f.store.rows, ownTask)
	f.store.idErr = nil
	if got := f.callError(ToolStartTask, `{"task_id":13}`); got != errNoOwnRow {
		t.Errorf("no row: %q, want %q", got, errNoOwnRow)
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
}

// TestRunStartTaskWithoutInbox: without an inbox start_task answers
// unavailable.
func TestRunStartTaskWithoutInbox(t *testing.T) {
	f := newFixture(t)
	if got, want := f.callError(ToolStartTask, `{"task_id":9}`), "write tools unavailable here"; got != want {
		t.Errorf("start: %q, want %q", got, want)
	}
}

// TestRunStartTaskStaysOffTheAsk: an ask token's start_task stays the
// ask's own (any task, the asked one included), and the ask's tools/list
// names start_task once.
func TestRunStartTaskStaysOffTheAsk(t *testing.T) {
	f, cmds := lifecycleFixture(t)
	accepted(t, f.call(ToolStartTask, `{}`))
	if len(cmds.accepted) != 1 || cmds.accepted[0].Task != ownTask || cmds.askers[0] != askAgent {
		t.Errorf("commands %+v by %v, want the asked task's start by %s", cmds.accepted, cmds.askers, askAgent)
	}
	n := 0
	for _, tl := range askToolList {
		if tl.Name == ToolStartTask {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the ask lists start_task %d times, want once", n)
	}
}
