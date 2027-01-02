package mcp

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// filedRow is Gordon task 13, a standalone task the own task's run filed
// (create_task): related to the own task.
var filedRow = store.TaskRow{ID: 13, Project: "gordon", Title: "Follow-up", Status: store.StatusBacklog,
	Mode: store.ModeDo}

// filedKey is the create key of a task the agents of task filer filed
// with create_task under request id r1, in project 3.
func filedKey(filer int64) string {
	return store.CreateKey(store.CreateTask, "3/"+store.AgentFiledTaskKey(ToolCreateTask, filer, "r1"))
}

// runStartFixture is the fixture with an inbox, its task token a run's,
// and task 13 filed by that run; task 9 is the own task's subtask and 8
// its parent (newFixture).
func runStartFixture(t *testing.T) (*fixture, *fakeCommands) {
	t.Helper()
	f, cmds := withCommands(t)
	f.store.rows[13] = filedRow
	f.store.relations[ownTask] = append(f.store.relations[ownTask],
		store.RelatedTask{Kind: store.RelatedRelated, ID: 13, Row: filedRow})
	f.store.createKeys = map[int64]string{13: filedKey(ownTask)}
	return f, cmds
}

// relate adds task id, with create key key, to the own task's
// relations as kind.
func relate(f *fixture, id int64, kind store.RelatedKind, key string) {
	row := filedRow
	row.ID = id
	f.store.rows[id] = row
	f.store.relations[ownTask] = append(f.store.relations[ownTask], store.RelatedTask{Kind: kind, ID: id, Row: row})
	f.store.createKeys[id] = key
}

// TestRunStartToolDescription: the run's start_task tells the model to
// start only on the owner's ask, and which tasks it may start.
func TestRunStartToolDescription(t *testing.T) {
	d := toolNamed(runToolList, ToolStartTask).Description
	for _, want := range []string{
		"send it only when the owner asks for that start, never on your own initiative",
		"task_id must name a task your task's runs filed with create_task or a subtask of your task",
		archivedNote,
	} {
		if !strings.Contains(d, want) {
			t.Errorf("description %q lacks %q", d, want)
		}
	}
}

// TestRunStartTaskStartsAnyTaskItFiled: a task the own task filed is
// started whatever its relation (here one it blocks).
func TestRunStartTaskStartsAnyTaskItFiled(t *testing.T) {
	f, cmds := runStartFixture(t)
	relate(f, 14, store.RelatedBlocking, filedKey(ownTask))
	accepted(t, f.call(ToolStartTask, `{"task_id":14,"request_id":"b"}`))
	want := []event.Command{{Key: "mcp-ask-start_task-b", Task: 14, Name: event.CommandStart}}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Errorf("commands %+v, want %+v", cmds.accepted, want)
	}
}

// TestRunStartTaskRefusesWhatItDidNotFile: a related task the own task
// neither filed nor has as a subtask (its parent, a blocker, a task
// another task filed, one without a create key) is refused, and so is
// one whose row is gone; a failed create key read is unavailable. None
// stores anything.
func TestRunStartTaskRefusesWhatItDidNotFile(t *testing.T) {
	// unfiled is the refusal's literal text, the model's to read.
	unfiled := func(id int) string {
		return "task " + strconv.Itoa(id) + " is neither a task your task filed (create_task) " +
			"nor a subtask of it: start_task starts only those"
	}
	f, cmds := runStartFixture(t)
	relate(f, 14, store.RelatedBlockedBy, "")
	relate(f, 15, store.RelatedRelated, filedKey(ownTask+10))
	relate(f, 16, store.RelatedRelated, "subtask:7/mcp-create_task-7-r1")
	relate(f, 17, store.RelatedRelated, filedKey(ownTask))
	delete(f.store.rows, 17)
	for args, want := range map[string]string{
		`{"task_id":8}`:  unfiled(8),
		`{"task_id":14}`: unfiled(14),
		`{"task_id":15}`: unfiled(15),
		`{"task_id":16}`: unfiled(16),
		`{"task_id":17}`: "task 17 not found",
	} {
		if got := f.callError(ToolStartTask, args); got != want {
			t.Errorf("%s: %q, want %q", args, got, want)
		}
	}
	f.store.createKeyErr = errors.New("boom")
	if got, want := f.callError(ToolStartTask, `{"task_id":13}`), "task row unavailable, retry later"; got != want {
		t.Errorf("failed read: %q, want %q", got, want)
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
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

// TestRunStartTaskNamesAnUnnamedAgent: a run whose task names no agent,
// or one that is no valid agent name, is recorded as
// notice.UnnamedAgent, never as the owner.
func TestRunStartTaskNamesAnUnnamedAgent(t *testing.T) {
	for _, name := range []string{"", "claude opus"} {
		f, cmds := runStartFixture(t)
		own := ownRow
		own.Agent = name
		f.store.rows[ownTask] = own
		accepted(t, f.call(ToolStartTask, `{"task_id":13}`))
		if !reflect.DeepEqual(cmds.askers, []string{"agent"}) {
			t.Errorf("agent %q: askers %v, want [agent]", name, cmds.askers)
		}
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
