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

// ep is a pointer to s, an edit field's value.
func ep(s string) *string { return &s }

// decodeResult reads a successful result's structured content into out.
func decodeResult(t *testing.T, r toolResult, out any) {
	t.Helper()
	if r.IsError || json.Unmarshal(r.StructuredContent, out) != nil {
		t.Fatalf("result %+v", r)
	}
}

// TestEditTaskQueuesThePatch: edit_task queues an edit carrying only the
// fields given, on the own task (task_id omitted or its own) or a
// subtask its agent created, attributed to the own task's agent, under
// the tool's key.
func TestEditTaskQueuesThePatch(t *testing.T) {
	for _, c := range []struct {
		name, args string
		task       int64
		edit       event.CommandEditFields
		note       string
	}{
		{"priority", `{"priority":"high"}`, ownTask, event.CommandEditFields{Priority: ep("high")}, editNote},
		{"priority normal, own task by id", `{"task_id":7,"priority":"normal"}`, ownTask,
			event.CommandEditFields{Priority: ep("normal")}, editNote},
		{"every field", `{"title":"T","description":"","agent":"codex","effort":"","priority":"low"}`, ownTask,
			event.CommandEditFields{Title: ep("T"), Description: ep(""), Agent: ep("codex"), Effort: ep(""),
				Priority: ep("low")}, editNote},
		{"a tolerated do mode, ignored and said so", `{"mode":"do","priority":"low"}`, ownTask,
			event.CommandEditFields{Priority: ep("low")}, editNote +
				" The mode sent was ignored: edit_task no longer changes a task's mode, and the task keeps the one it has."},
		{"created subtask", `{"task_id":9,"title":"Sub"}`, 9, event.CommandEditFields{Title: ep("Sub")}, editNote},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, cmds := withMoves(t)
			got := accepted(t, f.call(ToolEditTask, c.args))
			if got != (Accepted{TaskID: c.task, RequestID: "r1", Note: c.note}) {
				t.Errorf("answer %+v, want task %d under r1 with note %q", got, c.task, c.note)
			}
			want := []event.Command{{Key: "mcp-edit_task-r1", Task: c.task, Name: event.CommandEdit, Edit: &c.edit,
				Author: "claude-opus"}}
			if !reflect.DeepEqual(cmds.accepted, want) {
				t.Errorf("accepted %+v, want %+v", cmds.accepted, want)
			}
		})
	}
}

// TestEditTaskRequestIDReplay: a repeated request_id is the first
// request's duplicate, stored once.
func TestEditTaskRequestIDReplay(t *testing.T) {
	f, cmds := withMoves(t)
	first := accepted(t, f.call(ToolEditTask, `{"priority":"high","request_id":"e1"}`))
	again := accepted(t, f.call(ToolEditTask, `{"priority":"high","request_id":"e1"}`))
	if first.Duplicate || !again.Duplicate || again.RequestID != "e1" || len(cmds.accepted) != 1 ||
		cmds.accepted[0].Key != "mcp-edit_task-e1" {
		t.Fatalf("answers %+v %+v, commands %+v; want one stored under mcp-edit_task-e1", first, again, cmds.accepted)
	}
}

// TestEditTaskInvalid: a call changing nothing, a priority or mode none
// of the allowed ones (each message listing them), a blank title, an
// unknown argument and a bad request_id are invalid params, nothing
// queued.
func TestEditTaskInvalid(t *testing.T) {
	for _, c := range []struct{ args, want string }{
		{`{}`, "edit_task changes at least one of title, description, agent, effort, priority"},
		{`{"request_id":"e1"}`, "edit_task changes at least one of title, description, agent, effort, priority"},
		{`{"mode":"do"}`, "edit_task changes at least one of title, description, agent, effort, priority"},
		{`{"priority":"medium"}`, `priority "medium": must be one of [low normal high urgent]`},
		{`{"priority":"none"}`, `priority "none": must be one of [low normal high urgent]`},
		{`{"priority":""}`, `priority "": must be one of [low normal high urgent]`},
		{`{"mode":"ops"}`, `mode "ops": must be one of [do]`},
		{`{"title":" "}`, "title is required"},
		{`{"agent":""}`, "agent must be 1 to 64 characters of A-Z a-z 0-9 . _ -"},
		{`{"status":"done"}`, `invalid arguments: json: unknown field "status"`},
		{`{"priority":"low","request_id":"a b"}`, "request_id must be 1 to 64 characters of A-Z a-z 0-9 . _ : ~ -"},
	} {
		f, cmds := withMoves(t)
		a := f.rpc("tools/call", `{"name":"edit_task","arguments":`+c.args+`}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != c.want || len(cmds.accepted) != 0 {
			t.Errorf("%s: %+v, want invalid params %q", c.args, a.Error, c.want)
		}
	}
}

// TestEditTaskRefusals: a task the agent neither has nor created is
// refused, nothing queued; a failed inbox is unavailable.
func TestEditTaskRefusals(t *testing.T) {
	f, cmds := withMoves(t)
	if msg := f.callError(ToolEditTask, `{"task_id":8,"priority":"low"}`); msg !=
		"task 8 is neither your task nor a subtask you created" || len(cmds.accepted) != 0 {
		t.Errorf("related task: %q, commands %+v", msg, cmds.accepted)
	}
	cmds.err = errors.New("db down")
	if msg := f.callError(ToolEditTask, `{"priority":"low"}`); msg != "inbox unavailable, retry later" {
		t.Errorf("failed inbox: %q, want unavailable", msg)
	}
}

// TestEditTaskAuthorWithoutAgent: an own task without an agent sends the
// edit with no author: the router names the task's agent.
func TestEditTaskAuthorWithoutAgent(t *testing.T) {
	f, cmds := withMoves(t)
	row := f.store.rows[ownTask]
	row.Agent = ""
	f.store.rows[ownTask] = row
	accepted(t, f.call(ToolEditTask, `{"priority":"low"}`))
	if len(cmds.accepted) != 1 || cmds.accepted[0].Author != "" {
		t.Fatalf("commands %+v, want one without an author", cmds.accepted)
	}
}

// TestWorkstationEditsTheNamedTask: a workstation agent edits the task
// its task_id names, any task, under its identity, with a fresh request
// id; its edit_task says so.
func TestWorkstationEditsTheNamedTask(t *testing.T) {
	f, cmds := workstationFixture(t)
	got := accepted(t, f.call(ToolEditTask, `{"task_id":30,"priority":"urgent"}`))
	want := []event.Command{{Key: "mcp-edit_task-r1", Task: 30, Name: event.CommandEdit,
		Edit: &event.CommandEditFields{Priority: ep("urgent")}, Author: workstationClaude}}
	if !reflect.DeepEqual(cmds.accepted, want) || got.TaskID != 30 {
		t.Fatalf("answer %+v, commands %+v; want %+v", got, cmds.accepted, want)
	}
	tl := toolNamed(workstationToolList, ToolEditTask)
	props := tl.InputSchema["properties"].(map[string]any)
	if tl.Description != workstationEditDescription || !reflect.DeepEqual(props["task_id"], workstationTaskID) ||
		!reflect.DeepEqual(tl.InputSchema["required"], []string{"task_id"}) {
		t.Errorf("workstation edit_task %q %v", tl.Description, tl.InputSchema)
	}
}

// TestEditTaskSchema: edit_task names every field but mode, which it
// no longer offers, and the allowed priorities, requires none, and says which fields a live run
// or an open pull request refuses.
func TestEditTaskSchema(t *testing.T) {
	props := editTaskTool.InputSchema["properties"].(map[string]any)
	for _, k := range []string{"task_id", "request_id", "title", "description", "agent", "effort", "priority"} {
		if _, ok := props[k]; !ok {
			t.Errorf("edit_task lacks %s", k)
		}
	}
	if len(props) != 7 || editTaskTool.InputSchema["required"] != nil {
		t.Errorf("properties %v, required %v", props, editTaskTool.InputSchema["required"])
	}
	if got := props["priority"].(map[string]any)["enum"]; !reflect.DeepEqual(got, []string{"low", "normal", "high", "urgent"}) {
		t.Errorf("priority enum %v", got)
	}
	if _, ok := props["mode"]; ok {
		t.Error("edit_task still offers mode")
	}
	for _, s := range []string{"title, description (Markdown", "and priority are written whatever the task's state",
		"agent and effort, which a run takes", "refused while an agent run of the task is live", "pull request is open"} {
		if !strings.Contains(editTaskTool.Description, s) {
			t.Errorf("description %q lacks %q", editTaskTool.Description, s)
		}
	}
	if !strings.Contains(instructions, "edit_task") || !strings.Contains(workstationInstructions, "edit_task") ||
		!strings.Contains(globalChatInstructions, "edit_task") {
		t.Error("the server instructions do not name edit_task")
	}
}

// TestPriorityReads: get_task, list_subtasks and list_relations answer
// each task's priority, normal for a task the read has none of, read by the tasks'
// Gordon ids; a failed read is unavailable.
func TestPriorityReads(t *testing.T) {
	f := newFixture(t)
	f.store.priorities = map[int64]store.TaskPriority{ownTask: store.PriorityHigh, 9: store.PriorityLow}
	var task Task
	decodeResult(t, f.call(ToolGetTask, `{}`), &task)
	if task.Priority != "high" {
		t.Errorf("get_task priority %q, want high", task.Priority)
	}
	var subs Subtasks
	decodeResult(t, f.call(ToolListSubtasks, `{}`), &subs)
	if len(subs.Subtasks) != 1 || subs.Subtasks[0].Priority != "low" {
		t.Errorf("list_subtasks %+v, want 9's low", subs.Subtasks)
	}
	var rels Relations
	decodeResult(t, f.call(ToolListRelations, `{}`), &rels)
	if len(rels.Relations) != 2 || rels.Relations[0].Task.Priority != "normal" || rels.Relations[1].Task.Priority != "low" {
		t.Errorf("list_relations %+v, want 8 normal and 9 low", rels.Relations)
	}
	wantReads := [][]int64{{ownTask}, {8, 9}, {8, 9}}
	if !reflect.DeepEqual(f.store.prioReads, wantReads) {
		t.Errorf("priority reads %v, want %v", f.store.prioReads, wantReads)
	}
	f.store.prioErr = errors.New("db down")
	for _, tool := range []string{ToolGetTask, ToolListSubtasks} {
		if msg := f.callError(tool, `{}`); msg != "task priorities unavailable, retry later" {
			t.Errorf("%s with a failed read: %q, want unavailable", tool, msg)
		}
	}
}
