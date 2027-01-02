package mcp

import (
	"encoding/json"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// withCreateTask is withCommands with projects gordon and vigie
// configured and, with subs, a subtask reader whose latest run derives
// request ids.
func withCreateTask(t *testing.T, subs bool) (*fixture, *fakeCommands) {
	t.Helper()
	f, cmds := withCommands(t)
	reads := Reads{Store: f.store, Asks: liveAsks(), Commands: cmds,
		Projects: func(name string) bool { return name == "gordon" || name == "vigie" }}
	if subs {
		reads.Subtasks = &fakeSubtasks{run: "vik-7-gordon-impl-opus-retry2"}
	}
	next := f.server.newRequestID
	f.server = New(keyring(t), reads, "abc123",
		func(tool, result string) { f.observed = append(f.observed, tool+"/"+result) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.server.newRequestID = next
	return f, cmds
}

func createdTask(t *testing.T, r toolResult) CreatedTask {
	t.Helper()
	var c CreatedTask
	if r.IsError || json.Unmarshal(r.StructuredContent, &c) != nil {
		t.Fatalf("result %+v", r)
	}
	return c
}

// TestCreateTaskQueuesARelatedTask: create_task queues a create-task in
// the own task's project by default, related to the own task, with no
// origin, under a fresh request id.
func TestCreateTaskQueuesARelatedTask(t *testing.T) {
	f, cmds := withCreateTask(t, false)
	got := createdTask(t, f.call(ToolCreateTask, `{"title":"Flaky test","description":"Seen in CI.","mode":"do",`+
		`"agent":"codex","effort":"high"}`))
	if got != (CreatedTask{Project: "gordon", RequestID: "r1", Note: relatedTaskNote}) {
		t.Errorf("answer %+v", got)
	}
	want := []event.Command{{Key: "mcp-create_task-7-r1", Name: event.CommandCreateTask, Project: "gordon",
		NewTask: &event.CommandNewTask{Title: "Flaky test", Description: "Seen in CI.", Mode: event.NewTaskDo,
			Agent: "codex", Effort: "high",
			Relations: []event.CommandRelation{{Kind: event.RelationRelated, Other: ownTask}}}}}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Fatalf("accepted %+v, want %+v", cmds.accepted, want)
	}
	if !reflect.DeepEqual(cmds.filers, []int64{ownTask}) {
		t.Errorf("filers %v, want the own task", cmds.filers)
	}
	if !reflect.DeepEqual(f.observed, []string{"create_task/ok"}) {
		t.Errorf("observed %v", f.observed)
	}
}

// TestCreateTaskInAnotherProject: project names any configured project;
// a repeated request_id answers the first request's duplicate.
func TestCreateTaskInAnotherProject(t *testing.T) {
	f, cmds := withCreateTask(t, false)
	args := `{"project":"vigie","title":"Probe","mode":"do","request_id":"mine"}`
	if got := createdTask(t, f.call(ToolCreateTask, args)); got.Project != "vigie" || got.RequestID != "mine" || got.Duplicate {
		t.Fatalf("answer %+v", got)
	}
	if got := createdTask(t, f.call(ToolCreateTask, args)); !got.Duplicate || got.RequestID != "mine" {
		t.Fatalf("repeat %+v, want a duplicate", got)
	}
	if len(cmds.accepted) != 1 || cmds.accepted[0].Project != "vigie" || cmds.accepted[0].NewTask.Mode != event.NewTaskDo ||
		cmds.accepted[0].Key != "mcp-create_task-7-mine" {
		t.Fatalf("accepted %+v", cmds.accepted)
	}
}

// TestCreateTaskDerivesItsRequestID: without request_id the id is
// derived from the logical run (retry suffix stripped) and the call, so
// a retried identical call is stored once and a different one is new.
func TestCreateTaskDerivesItsRequestID(t *testing.T) {
	f, cmds := withCreateTask(t, true)
	args := `{"title":"Probe","mode":"do"}`
	first := createdTask(t, f.call(ToolCreateTask, args))
	again := createdTask(t, f.call(ToolCreateTask, args))
	other := createdTask(t, f.call(ToolCreateTask, `{"title":"Other","mode":"do"}`))
	wantID := derivedRequestID("vik-7-gordon-impl-opus", event.Command{Name: event.CommandCreateTask,
		Project: "gordon", NewTask: &event.CommandNewTask{Title: "Probe", Mode: event.NewTaskDo,
			Relations: []event.CommandRelation{{Kind: event.RelationRelated, Other: ownTask}}}})
	if first.RequestID != wantID || first.Duplicate || !again.Duplicate || again.RequestID != wantID ||
		other.RequestID == wantID || other.Duplicate {
		t.Fatalf("first %+v, again %+v, other %+v; want %q twice then a new id", first, again, other, wantID)
	}
	if len(cmds.accepted) != 2 {
		t.Fatalf("accepted %+v, want two commands", cmds.accepted)
	}
}

// TestCreateTaskRefusals: an unconfigured project, an ask, plan or
// discuss mode and a write without an inbox are refused,
// and nothing is queued.
func TestCreateTaskRefusals(t *testing.T) {
	f, cmds := withCreateTask(t, false)
	if msg := f.callError(ToolCreateTask, `{"project":"nowhere","title":"T","mode":"do"}`); msg != `project "nowhere" is not configured in Gordon` {
		t.Errorf("unconfigured project: %q", msg)
	}
	for _, args := range []string{`{"title":"T","mode":"ask"}`, `{"title":"T","mode":"plan"}`, `{"title":"T","mode":"discuss"}`} {
		a := f.rpc("tools/call", `{"name":"create_task","arguments":`+args+`}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != "mode must be one of [do]" {
			t.Errorf("%s: %+v, want invalid params", args, a.Error)
		}
	}
	if a := f.rpc("tools/call", `{"name":"create_task","arguments":{"mode":"do"}}`); a.Error == nil ||
		a.Error.Code != codeInvalidParams || !strings.Contains(a.Error.Message, "title") {
		t.Errorf("no title: %+v, want invalid params naming the title", a.Error)
	}
	if len(cmds.accepted) != 0 {
		t.Fatalf("accepted %+v, want none", cmds.accepted)
	}
	if msg := newFixture(t).callError(ToolCreateTask, `{"title":"T","mode":"do"}`); msg != "write tools unavailable here" {
		t.Errorf("without an inbox: %q", msg)
	}
}

// TestCreateTaskOmittedModeIsDo: the schema offers no mode and requires
// the title alone: a call without one queues a do task.
func TestCreateTaskOmittedModeIsDo(t *testing.T) {
	tl := toolNamed(toolList, ToolCreateTask)
	if got := tl.InputSchema["required"]; !reflect.DeepEqual(got, []string{"title"}) {
		t.Errorf("required %#v, want [title]", got)
	}
	if _, ok := tl.InputSchema["properties"].(map[string]any)["mode"]; ok {
		t.Error("create_task still offers mode")
	}
	f, cmds := withCreateTask(t, false)
	got := createdTask(t, f.call(ToolCreateTask, `{"title":"Flaky test"}`))
	if got != (CreatedTask{Project: "gordon", RequestID: "r1", Note: relatedTaskNote}) {
		t.Errorf("answer %+v", got)
	}
	if len(cmds.accepted) != 1 || cmds.accepted[0].NewTask == nil || cmds.accepted[0].NewTask.Mode != event.NewTaskDo {
		t.Fatalf("accepted %+v, want one do task", cmds.accepted)
	}
}

// TestCreateTaskToleratesDoMode: a call written when the tool offered
// mode, sending "do", queues the same do task as one without it.
func TestCreateTaskToleratesDoMode(t *testing.T) {
	f, cmds := withCreateTask(t, false)
	createdTask(t, f.call(ToolCreateTask, `{"title":"Flaky test","mode":"do"}`))
	if len(cmds.accepted) != 1 || cmds.accepted[0].NewTask == nil || cmds.accepted[0].NewTask.Mode != event.NewTaskDo {
		t.Fatalf("accepted %+v, want one do task", cmds.accepted)
	}
}

// relatedTaskNote is create_task's answer note for a task related to the
// caller's.
const relatedTaskNote = "Queued: Gordon creates the task in the project's backlog shortly, related to your " +
	"task; it starts only when the owner starts it or asks for its start (start_task). It appears in " +
	"list_relations once created."
