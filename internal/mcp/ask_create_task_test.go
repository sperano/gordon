package mcp

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestAskCreateTaskFilesABacklogTask: an ask's create_task queues the
// same create-task as a run's, in the project named (the asked task's
// when omitted), related to the asked task and filed by it, an omitted
// mode read as do: no proposal of the asked task, so no go to wait for.
func TestAskCreateTaskFilesABacklogTask(t *testing.T) {
	f, cmds := withAskCommands(t)
	first := createdTask(t, f.call(ToolCreateTask, `{"project":"dummy","title":"Flaky test",`+
		`"description":"Seen in CI.","agent":"codex","effort":"high"}`))
	second := createdTask(t, f.call(ToolCreateTask, `{"title":"Docs","mode":"do","request_id":"mine"}`))
	if first != (CreatedTask{Project: "dummy", RequestID: "r1", Note: relatedTaskNote}) ||
		second != (CreatedTask{Project: "gordon", RequestID: "mine", Note: relatedTaskNote}) {
		t.Fatalf("answers %+v %+v", first, second)
	}
	related := []event.CommandRelation{{Kind: event.RelationRelated, Other: ownTask}}
	want := []event.Command{
		{Key: "mcp-create_task-7-r1", Name: event.CommandCreateTask, Project: "dummy",
			NewTask: &event.CommandNewTask{Title: "Flaky test", Description: "Seen in CI.", Mode: event.NewTaskDo,
				Agent: "codex", Effort: "high", Relations: related}},
		{Key: "mcp-create_task-7-mine", Name: event.CommandCreateTask, Project: "gordon",
			NewTask: &event.CommandNewTask{Title: "Docs", Mode: event.NewTaskDo, Relations: related}},
	}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Fatalf("commands %+v, want %+v", cmds.accepted, want)
	}
	if !reflect.DeepEqual(cmds.filers, []int64{ownTask, ownTask}) {
		t.Errorf("filers %v, want the asked task twice", cmds.filers)
	}
}

// TestAskCreateTaskRefusals: an unconfigured project and a mode no
// agent's task takes are refused, nothing queued.
func TestAskCreateTaskRefusals(t *testing.T) {
	f, cmds := withAskCommands(t)
	if msg := f.callError(ToolCreateTask, `{"project":"nowhere","title":"T"}`); msg !=
		`project "nowhere" is not configured in Gordon` {
		t.Errorf("unconfigured: %q", msg)
	}
	a := f.rpc("tools/call", `{"name":"create_task","arguments":{"title":"T","mode":"ask"}}`)
	if a.Error == nil || a.Error.Code != codeInvalidParams || !strings.Contains(a.Error.Message, "mode must be one of [do]") {
		t.Errorf("ask mode: error %+v", a.Error)
	}
	if len(cmds.accepted) != 0 {
		t.Fatalf("commands %+v, want none", cmds.accepted)
	}
}

// TestAskCreateTaskListsTheBacklogTool: an ask token lists the task
// token's create_task, its arguments unchanged and its description
// promising no deduplication of a call without request_id.
func TestAskCreateTaskListsTheBacklogTool(t *testing.T) {
	a := newAskFixture(t).rpc("tools/list", "")
	var got struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal(a.Result, &got); err != nil {
		t.Fatal(err)
	}
	tl := toolNamed(got.Tools, ToolCreateTask)
	want := strings.Replace(createTaskTool.Description, derivedRequestIDNote, randomRequestIDNote, 1)
	if tl.Description != want {
		t.Errorf("description %q, want %q", tl.Description, want)
	}
	gotSchema, _ := json.Marshal(tl.InputSchema)
	wantSchema, _ := json.Marshal(createTaskTool.InputSchema)
	if string(gotSchema) != string(wantSchema) {
		t.Errorf("schema %s, want the task token's %s", gotSchema, wantSchema)
	}
}
