package mcp

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

const workstationClaude = "workstation-claude"

// workstationFixture is the fixture authenticated as the workstation
// claude agent, with an inbox, a subtask reader and request ids r1, r2...
func workstationFixture(t *testing.T) (*fixture, *fakeCommands) {
	t.Helper()
	f := newFixture(t)
	f.store.rows[2900] = gordonRow{30, store.TaskRow{Project: "gordon", Title: "web only"}}
	cmds := &fakeCommands{}
	k := keyring(t)
	token, err := k.MintIdentity(workstationClaude)
	if err != nil {
		t.Fatal(err)
	}
	f.token = token
	subs := &fakeSubtasks{run: "vik-2080-gordon-impl-opus"}
	f.server = New(k, Reads{Store: f.store, Commands: cmds, Subtasks: subs}, "abc123",
		func(tool, result string) { f.observed = append(f.observed, tool+"/"+result) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	n := 0
	f.server.newRequestID = func() string { n++; return "r" + string(rune('0'+n)) }
	return f, cmds
}

func TestWorkstationIdentities(t *testing.T) {
	want := []string{"cluster-triage", "global-chat", "workstation-claude", "workstation-codex", "workstation-opencode"}
	if !reflect.DeepEqual(Identities, want) {
		t.Fatalf("Identities %v, want %v", Identities, want)
	}
	for name, is := range map[string]bool{"workstation-claude": true, "workstation-codex": true,
		"workstation-opencode": true, "cluster-triage": false, "workstation-root": false, "workstation-": false} {
		if IsWorkstation(name) != is {
			t.Errorf("IsWorkstation(%q) = %v, want %v", name, !is, is)
		}
	}
}

// TestWorkstationTokens: each workstation identity's token authenticates
// that identity only, and is no task token.
func TestWorkstationTokens(t *testing.T) {
	k := keyring(t)
	for _, agent := range WorkstationAgents {
		name := IdentityWorkstationPrefix + agent
		token, err := k.MintIdentity(name)
		if err != nil || !strings.HasPrefix(token, "gmcp1_"+name+"_") {
			t.Fatalf("MintIdentity(%q) = %q, %v", name, token, err)
		}
		if p, err := k.Authenticate(token); err != nil || p != (Principal{Identity: name}) {
			t.Errorf("Authenticate(%s) = %+v, %v", name, p, err)
		}
		if task, err := k.Verify(token); !errors.Is(err, errBadToken) || task != 0 {
			t.Errorf("Verify(%s) = %d, %v; want errBadToken", name, task, err)
		}
	}
	claude, _ := k.MintIdentity(workstationClaude)
	mac := strings.SplitN(claude, "_", 3)[2]
	for name, token := range map[string]string{
		"claude's MAC, codex":  "gmcp1_workstation-codex_" + mac,
		"claude's MAC, triage": "gmcp1_cluster-triage_" + mac,
		"unknown agent":        "gmcp1_workstation-root_" + mac,
	} {
		if p, err := k.Authenticate(token); !errors.Is(err, errBadToken) || p != (Principal{}) {
			t.Errorf("%s: Authenticate = %+v, %v; want errBadToken", name, p, err)
		}
	}
}

// TestWorkstationToolsRequireTaskID: a workstation agent lists the task
// token's tools, each requiring task_id but create_task, and its own
// instructions.
func TestWorkstationToolsRequireTaskID(t *testing.T) {
	f, _ := workstationFixture(t)
	var list struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal(f.rpc("tools/list", "").Result, &list); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range list.Tools {
		names = append(names, tl.Name)
		if tl.Name == ToolCreateTask {
			continue // TestWorkstationCreateTaskSchema
		}
		required, _ := tl.InputSchema["required"].([]any)
		prop, _ := tl.InputSchema["properties"].(map[string]any)["task_id"].(map[string]any)
		if len(required) == 0 || required[0] != "task_id" || prop["minimum"] != float64(1) {
			t.Errorf("%s: required %v, task_id %v", tl.Name, required, prop)
		}
		if strings.Contains(tl.Description, derivedRequestIDNote) {
			t.Errorf("%s: description %q promises a derived request id", tl.Name, tl.Description)
		}
	}
	var want []string
	for _, tl := range toolList {
		want = append(want, tl.Name)
	}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("tools %v, want %v", names, want)
	}
	attachment := list.Tools[slices.IndexFunc(list.Tools, func(t tool) bool { return t.Name == ToolGetAttachment })]
	if req := attachment.InputSchema["required"]; !reflect.DeepEqual(req, []any{"task_id", "attachment_id"}) {
		t.Errorf("get_attachment required %v", req)
	}
	subtasks := list.Tools[slices.IndexFunc(list.Tools, func(t tool) bool { return t.Name == ToolCreateSubtasks })]
	if !strings.Contains(subtasks.Description, randomRequestIDNote) {
		t.Errorf("create_subtasks description %q", subtasks.Description)
	}
	var init struct {
		Instructions string `json:"instructions"`
	}
	if err := json.Unmarshal(f.rpc("initialize", `{}`).Result, &init); err != nil || init.Instructions != workstationInstructions {
		t.Fatalf("instructions %q, %v", init.Instructions, err)
	}
}

// TestWorkstationReadsTheNamedTask: the named task is the call's own:
// its relations are all listed, one hop away from it.
func TestWorkstationReadsTheNamedTask(t *testing.T) {
	f, _ := workstationFixture(t)
	var got Task
	if err := json.Unmarshal(f.call(ToolGetTask, `{"task_id":9}`).StructuredContent, &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != 9 || !got.Own {
		t.Errorf("get_task(9) = %+v, want task 9 as the call's own", got)
	}
	var rel struct {
		TaskID    int64 `json:"task_id"`
		Relations []struct {
			Task struct {
				ID int64 `json:"id"`
			} `json:"task"`
		} `json:"relations"`
	}
	// Parent 8's subtask 11 is two hops from task 7, one from 8.
	if err := json.Unmarshal(f.call(ToolListRelations, `{"task_id":8}`).StructuredContent, &rel); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, r := range rel.Relations {
		ids = append(ids, r.Task.ID)
	}
	if rel.TaskID != 8 || !reflect.DeepEqual(ids, []int64{7, 11}) {
		t.Errorf("list_relations(8) = %d %v, want 8 [7 11]", rel.TaskID, ids)
	}
	if !reflect.DeepEqual(f.observed, []string{"get_task/ok", "list_relations/ok"}) {
		t.Errorf("observed %v", f.observed)
	}
}

func TestWorkstationRefusesCallsWithoutATask(t *testing.T) {
	const want = "task_id is required: the Gordon id of the task the tool acts on"
	for _, args := range []string{`{}`, `null`, `{"task_id":0}`, `{"task_id":-3}`, `{"task_id":"7"}`} {
		f, _ := workstationFixture(t)
		a := f.rpc("tools/call", `{"name":"get_task","arguments":`+args+`}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != want {
			t.Errorf("%s: %+v", args, a.Error)
		}
		if !reflect.DeepEqual(f.observed, []string{"get_task/invalid"}) {
			t.Errorf("%s: observed %v", args, f.observed)
		}
	}
	f, _ := workstationFixture(t)
	a := f.rpc("tools/call", `{"name":"get_task","arguments":[7]}`)
	if a.Error == nil || a.Error.Message != "invalid arguments: want an object" {
		t.Errorf("array arguments: %+v", a.Error)
	}
	a = f.rpc("tools/call", `{"name":"find_triage_tasks","arguments":{"task_id":7}}`)
	if a.Error == nil || a.Error.Message != "unknown tool: find_triage_tasks" {
		t.Errorf("triage tool: %+v", a.Error)
	}
	a = f.rpc("tools/call", `{"arguments":{"task_id":7}}`)
	if a.Error == nil || a.Error.Message != "invalid params: want {name, arguments}" {
		t.Errorf("no name: %+v", a.Error)
	}
	if want := []string{"get_task/invalid", "other/invalid", "other/invalid"}; !reflect.DeepEqual(f.observed, want) {
		t.Errorf("observed %v, want %v", f.observed, want)
	}
}

func TestWorkstationTaskFailures(t *testing.T) {
	f, _ := workstationFixture(t)
	f.store.idErr = map[int64]error{40: errors.New("down")}
	for _, c := range []struct{ args, want string }{
		{`{"task_id":99}`, "task 99 not found"},
		{`{"task_id":40}`, "task row unavailable, retry later"},
	} {
		if got := f.callError(ToolGetTask, c.args); got != c.want {
			t.Errorf("%s: %q, want %q", c.args, got, c.want)
		}
	}
	want := []string{"get_task/not_found", "get_task/unavailable"}
	if !reflect.DeepEqual(f.observed, want) {
		t.Errorf("observed %v, want %v", f.observed, want)
	}
}

// TestWorkstationReachesATaskWithoutAVikunjaID: a task Gordon created is
// read and written like any other, named by its task key.
func TestWorkstationReachesATaskWithoutAVikunjaID(t *testing.T) {
	f, cmds := workstationFixture(t)
	var got Task
	if err := json.Unmarshal(f.call(ToolGetTask, `{"task_id":30}`).StructuredContent, &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != 30 || got.Title != "web only" {
		t.Errorf("get_task(30) = %+v", got)
	}
	accepted(t, f.call(ToolPostComment, `{"task_id":30,"text":"Done."}`))
	want := []event.Command{{Key: "mcp-post_comment-r1", Task: 2900, Name: event.CommandComment, Text: "Done.",
		Author: workstationClaude}}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Fatalf("commands %+v, want %+v", cmds.accepted, want)
	}
}

// TestWorkstationWritesOnTheNamedTask: a write lands on the named task,
// a comment attributed to the workstation agent.
func TestWorkstationWritesOnTheNamedTask(t *testing.T) {
	f, cmds := workstationFixture(t)
	comment := accepted(t, f.call(ToolPostComment, `{"task_id":9,"text":"Done."}`))
	flag := accepted(t, f.call(ToolSetFlag, `{"task_id":7,"flag":"local","value":true,"request_id":"mine"}`))
	want := []event.Command{
		{Key: "mcp-post_comment-r1", Task: 2108, Name: event.CommandComment, Text: "Done.", Author: workstationClaude},
		{Key: "mcp-set_flag-mine", Task: ownTask, Name: event.CommandSetFlag,
			Flag: &event.CommandFlag{Name: event.FlagLocal, Set: true}},
	}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Fatalf("commands %+v, want %+v", cmds.accepted, want)
	}
	if comment != (Accepted{TaskID: 9, RequestID: "r1", Note: acceptedNote}) ||
		flag != (Accepted{TaskID: 7, RequestID: "mine", Note: acceptedNote}) {
		t.Errorf("answers %+v %+v", comment, flag)
	}
}

// TestWorkstationSubtasksGetARandomRequestID: a workstation call is no
// task run's, so a call without request_id is never derived from the
// task's run, and the same call again is a new request.
func TestWorkstationSubtasksGetARandomRequestID(t *testing.T) {
	f, cmds := workstationFixture(t)
	first := accepted(t, f.call(ToolCreateSubtask, `{"task_id":7,"title":"Split"}`))
	again := accepted(t, f.call(ToolCreateSubtask, `{"task_id":7,"title":"Split"}`))
	if first.RequestID != "r1" || again.RequestID != "r2" || again.Duplicate || len(cmds.accepted) != 2 {
		t.Fatalf("answers %+v %+v, commands %+v", first, again, cmds.accepted)
	}
}

// TestWorkstationEmptyRequestIDGetsARandomOne: an empty or null
// request_id is no request id, so it is replaced like a missing one
// instead of being derived from the task's run.
func TestWorkstationEmptyRequestIDGetsARandomOne(t *testing.T) {
	f, cmds := workstationFixture(t)
	empty := accepted(t, f.call(ToolCreateSubtask, `{"task_id":7,"title":"Split","request_id":""}`))
	null := accepted(t, f.call(ToolCreateSubtask, `{"task_id":7,"title":"Split","request_id":null}`))
	if empty.RequestID != "r1" || null.RequestID != "r2" || null.Duplicate || len(cmds.accepted) != 2 {
		t.Fatalf("answers %+v %+v, commands %+v", empty, null, cmds.accepted)
	}
}

// TestTaskTokenCommentHasNoAuthor: a task's agent's reply is attributed
// to the task's agent by the router, never by the token.
func TestTaskTokenCommentHasNoAuthor(t *testing.T) {
	f, cmds := withCommands(t)
	accepted(t, f.call(ToolPostComment, `{"text":"hi"}`))
	if len(cmds.accepted) != 1 || cmds.accepted[0].Author != "" {
		t.Fatalf("commands %+v, want one without an author", cmds.accepted)
	}
}

// TestWorkstationNonStringRequestIDIsRejected: a request_id that is not
// a string is kept for the tool to reject, never replaced by a random one.
func TestWorkstationNonStringRequestIDIsRejected(t *testing.T) {
	f, cmds := workstationFixture(t)
	a := f.rpc("tools/call", `{"name":"create_subtask","arguments":{"task_id":7,"title":"Split","request_id":5}}`)
	want := "invalid arguments: json: cannot unmarshal number into Go struct field subtaskArgs.request_id of type string"
	if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != want {
		t.Fatalf("error %+v, want %q", a.Error, want)
	}
	if len(cmds.accepted) != 0 || !reflect.DeepEqual(f.observed, []string{"create_subtask/invalid"}) {
		t.Errorf("commands %+v, observed %v", cmds.accepted, f.observed)
	}
}
