package mcp

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// workstationTool is the tool name in the workstation agent's tools/list.
func workstationTool(t *testing.T, f *fixture, name string) tool {
	t.Helper()
	var list struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal(f.rpc("tools/list", "").Result, &list); err != nil {
		t.Fatal(err)
	}
	for _, tl := range list.Tools {
		if tl.Name == name {
			return tl
		}
	}
	t.Fatalf("no tool %s in %+v", name, list.Tools)
	return tool{}
}

// TestWorkstationCreateTaskSchema: a workstation agent's create_task
// takes task_id as optional and project as required without it only:
// with task_id, project defaults to that task's.
func TestWorkstationCreateTaskSchema(t *testing.T) {
	f, _ := workstationFixture(t)
	tl := workstationTool(t, f, ToolCreateTask)
	if req := tl.InputSchema["required"]; !reflect.DeepEqual(req, []any{"title"}) {
		t.Errorf("required %v, want title", req)
	}
	props := tl.InputSchema["properties"].(map[string]any)
	wantID := map[string]any{"type": "integer", "minimum": float64(1), "description": "Gordon id of a task to " +
		"relate the new task to (\"your task\"); omitted: none, and project is required."}
	if !reflect.DeepEqual(props["task_id"], wantID) {
		t.Errorf("task_id %v, want %v", props["task_id"], wantID)
	}
	if got := props["project"].(map[string]any)["description"]; got != "Gordon project name: required without "+
		"task_id; with it, defaults to that task's project." {
		t.Errorf("project description %q", got)
	}
	if !strings.Contains(tl.Description, "File a standalone task (not a subtask) in a configured project: work "+
		"the owner asked for, a follow-up or a bug you found. With task_id, Gordon relates it to that task; "+
		"without, to no task. It is left in the backlog: nothing starts it but the owner.") {
		t.Errorf("description %q", tl.Description)
	}
	var init struct {
		Instructions string `json:"instructions"`
	}
	if err := json.Unmarshal(f.rpc("initialize", `{}`).Result, &init); err != nil ||
		!strings.Contains(init.Instructions, "create_task alone takes it as optional: without task_id it files the "+
			"task in the project it names, related to no task.") {
		t.Errorf("instructions %q, %v", init.Instructions, err)
	}
	// The task token's create_task keeps project optional.
	if req := createTaskTool.InputSchema["required"]; !reflect.DeepEqual(req, []string{"title"}) {
		t.Errorf("task token's required %v", req)
	}
}

// TestWorkstationCreateTaskWithoutTaskID: without task_id the task is
// queued in the named project, related to no task, filed under
// tasklessFiler with a fresh request id per call.
func TestWorkstationCreateTaskWithoutTaskID(t *testing.T) {
	f, cmds := workstationFixture(t)
	args := `{"project":"vigie","title":"Probe","mode":"do"}`
	first := createdTask(t, f.call(ToolCreateTask, args))
	again := createdTask(t, f.call(ToolCreateTask, args))
	if first != (CreatedTask{Project: "vigie", RequestID: "r1", Note: unrelatedTaskNote}) ||
		again != (CreatedTask{Project: "vigie", RequestID: "r2", Note: unrelatedTaskNote}) {
		t.Errorf("answers %+v %+v", first, again)
	}
	newTask := &event.CommandNewTask{Title: "Probe", Mode: event.NewTaskDo}
	want := []event.Command{
		{Key: "mcp-create_task-0-r1", Name: event.CommandCreateTask, Project: "vigie", NewTask: newTask},
		{Key: "mcp-create_task-0-r2", Name: event.CommandCreateTask, Project: "vigie", NewTask: newTask},
	}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Fatalf("accepted %+v, want %+v", cmds.accepted, want)
	}
	if !reflect.DeepEqual(cmds.filers, []int64{tasklessFiler, tasklessFiler}) {
		t.Errorf("filers %v, want the taskless filer", cmds.filers)
	}
	if !reflect.DeepEqual(f.observed, []string{"create_task/ok", "create_task/ok"}) {
		t.Errorf("observed %v", f.observed)
	}
}

// TestWorkstationCreateTaskWithoutTaskIDReadsNoTask: no task row is
// read, so a store that fails every read does not refuse the call.
func TestWorkstationCreateTaskWithoutTaskIDReadsNoTask(t *testing.T) {
	f, cmds := workstationFixture(t)
	f.store.idErr = map[int64]error{}
	for _, r := range f.store.rows {
		f.store.idErr[r.id] = store.ErrNoTask
	}
	createdTask(t, f.call(ToolCreateTask, `{"project":"gordon","title":"T","mode":"do"}`))
	if len(cmds.accepted) != 1 || cmds.accepted[0].NewTask.Relations != nil {
		t.Fatalf("accepted %+v, want one task with no relations", cmds.accepted)
	}
}

// TestWorkstationCreateTaskRefusals: without task_id, a missing or
// unconfigured project and a full limit are refused; a task_id given
// but not a task id is refused as for every tool. Nothing is queued.
func TestWorkstationCreateTaskRefusals(t *testing.T) {
	f, cmds := workstationFixture(t)
	f.server.reads.Projects = func(name string) bool { return name == "gordon" }
	for args, want := range map[string]string{
		`{"title":"T","mode":"do"}`:                                  "project is required without task_id",
		`{"project":"","title":"T","mode":"do"}`:                     "project is required without task_id",
		`{"task_id":0,"project":"gordon","title":"T","mode":"do"}`:   "task_id is required: the Gordon id of the task the tool acts on",
		`{"task_id":"7","project":"gordon","title":"T","mode":"do"}`: "task_id is required: the Gordon id of the task the tool acts on",
		`{"project":"gordon","title":"T","mode":"ask"}`:              "mode must be one of [do]",
	} {
		a := f.rpc("tools/call", `{"name":"create_task","arguments":`+args+`}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != want {
			t.Errorf("%s: %+v, want %q", args, a.Error, want)
		}
	}
	if msg := f.callError(ToolCreateTask, `{"project":"nowhere","title":"T","mode":"do"}`); msg != `project "nowhere" is not configured in Gordon` {
		t.Errorf("unconfigured project: %q", msg)
	}
	cmds.err = &store.AgentLimitError{Budget: store.RunBudget, Limit: store.LimitProjectCommands,
		Max: store.MaxAgentProjectCommands, FreesAt: testFreesAt}
	if msg := f.callError(ToolCreateTask, `{"project":"gordon","title":"T","mode":"do"}`); msg != "the agent limit "+
		"of 60 filed tasks in total within 1h0m0s is reached; room frees up at 2026-12-20T15:04:05Z, retry then" {
		t.Errorf("limit: %q", msg)
	}
	if len(cmds.accepted) != 0 {
		t.Fatalf("accepted %+v, want none", cmds.accepted)
	}
}

// TestWorkstationCreateTaskWithTaskID: with task_id the task is related
// to the named task and filed under it, in its project by default.
func TestWorkstationCreateTaskWithTaskID(t *testing.T) {
	f, cmds := workstationFixture(t)
	got := createdTask(t, f.call(ToolCreateTask, `{"task_id":7,"title":"Follow-up","mode":"do"}`))
	if got != (CreatedTask{Project: "gordon", RequestID: "r1", Note: createTaskNote}) {
		t.Errorf("answer %+v", got)
	}
	want := []event.Command{{Key: "mcp-create_task-2080-r1", Name: event.CommandCreateTask, Project: "gordon",
		NewTask: &event.CommandNewTask{Title: "Follow-up", Mode: event.NewTaskDo,
			Relations: []event.CommandRelation{{Kind: event.RelationRelated, Other: ownTask}}}}}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Fatalf("accepted %+v, want %+v", cmds.accepted, want)
	}
	if !reflect.DeepEqual(cmds.filers, []int64{ownTask}) {
		t.Errorf("filers %v, want the named task", cmds.filers)
	}
}

// TestGlobalChatCreateTaskWithoutTaskID: the global chat shares the
// workstation agent's create_task: no task_id, no relation.
func TestGlobalChatCreateTaskWithoutTaskID(t *testing.T) {
	f, cmds := globalChatWriter(t)
	got := createdTask(t, f.call(ToolCreateTask, `{"project":"gordon","title":"T","mode":"do"}`))
	if got != (CreatedTask{Project: "gordon", RequestID: "r1", Note: unrelatedTaskNote}) {
		t.Errorf("answer %+v", got)
	}
	want := []event.Command{{Key: "mcp-create_task-0-r1", Name: event.CommandCreateTask, Project: "gordon",
		NewTask: &event.CommandNewTask{Title: "T", Mode: event.NewTaskDo}}}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Fatalf("accepted %+v, want %+v", cmds.accepted, want)
	}
	a := f.rpc("tools/call", `{"name":"create_task","arguments":{"title":"T","mode":"do"}}`)
	if a.Error == nil || a.Error.Message != "project is required without task_id" {
		t.Errorf("no project: %+v", a.Error)
	}
}
