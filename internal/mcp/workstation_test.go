package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// noVikunjaRow is Gordon task 13, created in Gordon: it has no Vikunja
// task.
var noVikunjaRow = store.TaskRow{VikunjaID: store.NoVikunjaID, Project: "gordon", Title: "native"}

// asWorkstation switches f to the workstation token and adds task 13.
func asWorkstation(t *testing.T, f *fixture) *fixture {
	t.Helper()
	token, err := keyring(t).MintIdentity(IdentityWorkstation)
	if err != nil {
		t.Fatal(err)
	}
	f.token = token
	f.store.rows[store.NoVikunjaID] = gordonRow{13, noVikunjaRow}
	return f
}

func workstationFixture(t *testing.T) (*fixture, *fakeCommands) {
	f, cmds := withCommands(t)
	return asWorkstation(t, f), cmds
}

func TestWorkstationIdentitySeesTheTaskToolsRequiringTaskID(t *testing.T) {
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
		required, _ := tl.InputSchema["required"].([]any)
		props, _ := tl.InputSchema["properties"].(map[string]any)
		id, _ := props["task_id"].(map[string]any)
		if len(required) == 0 || required[0] != "task_id" || id["minimum"] != float64(1) {
			t.Errorf("%s: required %v, task_id %v; want task_id required, from 1", tl.Name, required, id)
		}
	}
	want := []string{ToolGetTask, ToolReadTranscript, ToolListRelations, ToolListSubtasks, ToolListAttachments,
		ToolGetAttachment, ToolSetPostMergeSteps, ToolPostComment, ToolCreateSubtask, ToolSetRelation, ToolSetFlag,
		ToolCreateSubtasks}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("tools %v, want %v", names, want)
	}
	var init struct {
		Instructions string `json:"instructions"`
	}
	if err := json.Unmarshal(f.rpc("initialize", `{}`).Result, &init); err != nil || init.Instructions != workstationInstructions {
		t.Fatalf("instructions %q, %v", init.Instructions, err)
	}
	for _, name := range []string{ToolMoveTask, ToolWaitSubtasks, ToolListPostMergeSteps, ToolFileTriageTask} {
		a := f.rpc("tools/call", `{"name":"`+name+`","arguments":{"task_id":7}}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != "unknown tool: "+name {
			t.Errorf("%s as the workstation: %+v", name, a.Error)
		}
	}
}

// TestWorkstationToolDescriptionsNameTheTaskCalled: every workstation
// tool says it acts on the task task_id names, and list_relations and
// list_subtasks drop the task token's related-to-yours limit.
func TestWorkstationToolDescriptionsNameTheTaskCalled(t *testing.T) {
	f, _ := workstationFixture(t)
	var list struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal(f.rpc("tools/list", "").Result, &list); err != nil {
		t.Fatal(err)
	}
	const note = `Acts on the task task_id names, any task: "your task" below means it. `
	want := map[string]string{
		ToolListRelations: note + "Every task related to the task named: parent, subtask, blocked_by, blocking, " +
			"related, each with its status.",
		ToolListSubtasks: note + "The task named's subtasks with their status, mode and agent.",
		ToolSetFlag: note + "Set or clear a flag of your task: local (only an agent on the owner's machine can " +
			"finish it) or manual_steps (the owner runs steps by hand after the merge; declare runnable steps with " +
			"set_post_merge_steps instead).",
	}
	for _, tl := range list.Tools {
		if w, ok := want[tl.Name]; ok && tl.Description != w {
			t.Errorf("%s: %q, want %q", tl.Name, tl.Description, w)
		}
		if !strings.HasPrefix(tl.Description, note) {
			t.Errorf("%s: %q lacks the scope note", tl.Name, tl.Description)
		}
	}
	for _, tl := range toolList {
		if strings.HasPrefix(tl.Description, note) {
			t.Errorf("task token's %s carries the workstation note", tl.Name)
		}
	}
}

// TestWorkstationWriteLimitNamesBothLimits: a workstation write past a
// limit is refused naming its task's and the workstation's.
func TestWorkstationWriteLimitNamesBothLimits(t *testing.T) {
	f, cmds := workstationFixture(t)
	cmds.err = fmt.Errorf("accept: %w", store.ErrAgentCommandLimit)
	want := "the task reached its limit of 60 writes per 1h0m0s, or the workstation its limit of 120 writes " +
		"per 1h0m0s across tasks, retry later"
	if msg := f.callError(ToolPostComment, `{"task_id":10,"text":"a"}`); msg != want {
		t.Errorf("limit: %q", msg)
	}
	if want := []string{ToolPostComment + "/" + ResultRefused}; !reflect.DeepEqual(f.observed, want) {
		t.Errorf("observed %v, want %v", f.observed, want)
	}
}

// TestWorkstationLeavesTheTaskTokensSchemas: requiring task_id for the
// workstation does not touch the task token's tools.
func TestWorkstationLeavesTheTaskTokensSchemas(t *testing.T) {
	f := newFixture(t)
	var list struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal(f.rpc("tools/list", "").Result, &list); err != nil {
		t.Fatal(err)
	}
	for _, tl := range list.Tools {
		required, _ := tl.InputSchema["required"].([]any)
		for _, r := range required {
			if r == "task_id" {
				t.Errorf("%s requires task_id for a task token", tl.Name)
			}
		}
		if props, _ := tl.InputSchema["properties"].(map[string]any); tl.Name == ToolPostComment && props["task_id"] != nil {
			t.Errorf("post_comment takes task_id for a task token")
		}
	}
}

// TestWorkstationReadsAnyTask: task 10 is related to no task, 11 two
// relations away from 2080's task; the workstation reads both, and all
// of 8's relations.
func TestWorkstationReadsAnyTask(t *testing.T) {
	f, _ := workstationFixture(t)
	var got Task
	if err := json.Unmarshal(f.call(ToolGetTask, `{"task_id":11}`).StructuredContent, &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != 11 || got.VikunjaID != 2300 || got.Title != "M1.9" || got.Own {
		t.Errorf("get_task(11) = %+v; want task 11, not own", got)
	}
	var rel Relations
	if err := json.Unmarshal(f.call(ToolListRelations, `{"task_id":8}`).StructuredContent, &rel); err != nil {
		t.Fatal(err)
	}
	if rel.TaskID != 8 || len(rel.Relations) != 2 || rel.Relations[1].Task.ID != 11 {
		t.Errorf("list_relations(8) = %+v; want 7 and 11", rel)
	}
	f.call(ToolReadTranscript, `{"task_id":10,"after":3,"limit":5}`)
	if f.store.read != [3]int64{10, 3, 5} {
		t.Errorf("transcript read %v, want task 10 after 3, 5 entries", f.store.read)
	}
	var native Task
	if err := json.Unmarshal(f.call(ToolGetTask, `{"task_id":13}`).StructuredContent, &native); err != nil {
		t.Fatal(err)
	}
	if native.ID != 13 || native.VikunjaID != store.NoVikunjaID || native.Title != "native" || native.Own {
		t.Errorf("get_task(13) = %+v; want task 13 without a Vikunja task", native)
	}
	if want := []string{"get_task/ok", "list_relations/ok", "read_transcript/ok", "get_task/ok"}; !reflect.DeepEqual(f.observed, want) {
		t.Errorf("observed %v, want %v", f.observed, want)
	}
}

func TestWorkstationRefusesCallsWithoutATaskID(t *testing.T) {
	f, cmds := workstationFixture(t)
	for args, want := range map[string]string{
		`{}`:                              "task_id is required",
		`null`:                            "task_id is required",
		`{"text":"hi"}`:                   "task_id is required",
		`{"task_id":0,"text":"hi"}`:       "task_id must be a positive Gordon task id",
		`{"task_id":-1,"text":"hi"}`:      "task_id must be a positive Gordon task id",
		`{"task_id":"7","text":"hi"}`:     "task_id must be a positive Gordon task id",
		`{"task_id":1.5,"text":"hi"}`:     "task_id must be a positive Gordon task id",
		`[7]`:                             "invalid arguments: ",
		`{"task_id":7,"text":"hi","x":1}`: `invalid arguments: json: unknown field "x"`,
	} {
		a := f.rpc("tools/call", `{"name":"post_comment","arguments":`+args+`}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || !strings.HasPrefix(a.Error.Message, want) {
			t.Errorf("post_comment(%s): %+v; want %q", args, a.Error, want)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("accepted %+v, want none", cmds.accepted)
	}
}

func TestWorkstationUnknownOrUnreadableTask(t *testing.T) {
	f, _ := workstationFixture(t)
	if msg := f.callError(ToolGetTask, `{"task_id":99}`); msg != "task 99 not found" {
		t.Errorf("unknown task: %q", msg)
	}
	f.store.idErr = map[int64]error{10: errors.New("db down")}
	if msg := f.callError(ToolGetTask, `{"task_id":10}`); msg != "task row unavailable, retry later" {
		t.Errorf("failed read: %q", msg)
	}
	if want := []string{"get_task/not_found", "get_task/unavailable"}; !reflect.DeepEqual(f.observed, want) {
		t.Errorf("observed %v, want %v", f.observed, want)
	}
}

// TestWorkstationWritesTheNamedTask: a write acts on the task named, and
// a reply is the workstation's whatever the task's agent.
func TestWorkstationWritesTheNamedTask(t *testing.T) {
	f, cmds := workstationFixture(t)
	a := accepted(t, f.call(ToolPostComment, `{"task_id":10,"text":"Done."}`))
	if a.TaskID != 10 || a.RequestID != "r1" || a.Duplicate {
		t.Errorf("answer %+v", a)
	}
	accepted(t, f.call(ToolSetFlag, `{"task_id":7,"flag":"local","value":false,"request_id":"q1"}`))
	// 11 is a subtask of 8: relatable from 8, as from a task token of 8.
	accepted(t, f.call(ToolSetRelation, `{"task_id":8,"kind":"related","other_task_id":11}`))
	want := []event.Command{
		{Key: "mcp-ws-post_comment-r1", Task: 2200, Name: event.CommandComment, Text: "Done.", Agent: IdentityWorkstation},
		{Key: "mcp-ws-set_flag-q1", Task: ownTask, Name: event.CommandSetFlag, Flag: &event.CommandFlag{Name: event.FlagLocal}},
		{Key: "mcp-ws-set_relation-r2", Task: 2074, Name: event.CommandSetRelation,
			Relation: &event.CommandRelation{Kind: event.RelationRelated, Other: 2300}},
	}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Errorf("accepted %+v, want %+v", cmds.accepted, want)
	}
}

// TestWorkstationSetRelationKeepsTheTaskTokensReach: the named task
// relates only to its project's tasks or those already related to it.
func TestWorkstationSetRelationKeepsTheTaskTokensReach(t *testing.T) {
	f, cmds := workstationFixture(t)
	if msg := f.callError(ToolSetRelation, `{"task_id":7,"kind":"related","other_task_id":12}`); msg !=
		"task 12 is neither in your task's project nor related to it" {
		t.Errorf("refusal %q", msg)
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("accepted %+v, want none", cmds.accepted)
	}
}

func TestWorkstationRefusesWritesToATaskWithoutVikunja(t *testing.T) {
	f, cmds := workstationFixture(t)
	if msg := f.callError(ToolPostComment, `{"task_id":13,"text":"hi"}`); msg !=
		"task 13 has no Vikunja task: writes to it are not supported yet" {
		t.Errorf("refusal %q", msg)
	}
	if len(cmds.accepted) != 0 || !reflect.DeepEqual(f.observed, []string{"post_comment/refused"}) {
		t.Errorf("accepted %+v, observed %v", cmds.accepted, f.observed)
	}
}

func TestWorkstationDeclaresTheNamedTasksSteps(t *testing.T) {
	f, steps := withSteps(t, stepsRules)
	asWorkstation(t, f)
	r := f.call(ToolSetPostMergeSteps, `{"task_id":8,"steps":[{"recipe":"onboard-apply"}]}`)
	var got StepsAnswer
	if err := json.Unmarshal(r.StructuredContent, &got); err != nil || r.IsError {
		t.Fatalf("answer %+v, %v", r, err)
	}
	if got.TaskID != 8 || !reflect.DeepEqual(steps.declared, []any{int64(2074), IdentityWorkstation}) {
		t.Errorf("answer %+v, declared %v; want task 8's (Vikunja 2074) by the workstation", got, steps.declared)
	}
	again := f.call(ToolSetPostMergeSteps, `{"task_id":8,"steps":[]}`)
	if again.IsError || len(steps.steps[2074].Declared) != 0 {
		t.Errorf("replace own: %+v, declared %v; want its own steps cleared", again, steps.steps[2074].Declared)
	}
}

// TestWorkstationKeepsTheAgentsSteps: the workstation token reaches
// every task, so it cannot replace steps the task's agent declared.
func TestWorkstationKeepsTheAgentsSteps(t *testing.T) {
	f, steps := withSteps(t, stepsRules)
	agents := []profile.Step{{Recipe: "onboard-apply", Args: []string{"plan"}}}
	steps.steps[2074] = route.Steps{Declared: agents}
	steps.by = map[int64]string{2074: stepsDeclarer}
	asWorkstation(t, f)
	got := f.callError(ToolSetPostMergeSteps, `{"task_id":8,"steps":[]}`)
	want := "task 8's steps were declared by its agent: the workstation may replace only steps it declared"
	if got != want {
		t.Errorf("error %q, want %q", got, want)
	}
	if kept := steps.steps[2074].Declared; !reflect.DeepEqual(kept, agents) || len(steps.declared) != 0 {
		t.Errorf("declared %+v (%v), want the agent's kept", kept, steps.declared)
	}
	if !reflect.DeepEqual(f.observed, []string{"set_post_merge_steps/refused"}) {
		t.Errorf("observed %v", f.observed)
	}
}

// TestWorkstationStepsUnavailable: a store failure other than another
// declarer's steps answers the workstation as unavailable.
func TestWorkstationStepsUnavailable(t *testing.T) {
	f, steps := withSteps(t, stepsRules)
	steps.err = errors.New("db down")
	asWorkstation(t, f)
	if got := f.callError(ToolSetPostMergeSteps, `{"task_id":8,"steps":[]}`); got != "post-merge steps unavailable, retry later" {
		t.Errorf("declare failure %q", got)
	}
	if !reflect.DeepEqual(f.observed, []string{"set_post_merge_steps/unavailable"}) {
		t.Errorf("observed %v", f.observed)
	}
}

// TestTaskTokenCommentNamesNoAgent: only the workstation names its
// reply's agent; a task token's leaves it to the task's agent.
func TestTaskTokenCommentNamesNoAgent(t *testing.T) {
	f, cmds := withCommands(t)
	accepted(t, f.call(ToolPostComment, `{"text":"hi"}`))
	if len(cmds.accepted) != 1 || cmds.accepted[0].Agent != "" {
		t.Errorf("accepted %+v, want one comment without an agent", cmds.accepted)
	}
}
