package mcp

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// planRequestKey is the planning request planFixtureToken's token names.
const planRequestKey = "web-r1"

// planningFixture is planFixture with an inbox and the planning token of
// the asked task's request planRequestKey.
func planningFixture(t *testing.T) (*fixture, *fakePlans, *fakeCommands) {
	t.Helper()
	f := newFixture(t)
	plans, cmds := &fakePlans{}, &fakeCommands{}
	f.server = New(keyring(t), Reads{Store: f.store, Asks: liveAsks(), Plans: plans, Commands: cmds}, "abc123",
		func(tool, result string) { f.observed = append(f.observed, tool+"/"+result) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	withRoster(f, rosterDispatch(), &fakeRosterSettings{})
	token, err := keyring(t).MintPlan(ownTask, askAgent, planRequestKey)
	if err != nil {
		t.Fatal(err)
	}
	f.token = token
	return f, plans, cmds
}

// TestPlanningTokenListsTheAsksTools: a planning token lists exactly an
// ask token's tools, so an ask Session's proxy, which lists once with its
// first turn's token, keeps create_task and the owner's tools for its
// later asks after a Plan Now; its instructions are the planning ones.
func TestPlanningTokenListsTheAsksTools(t *testing.T) {
	f, _, _ := planningFixture(t)
	var got struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal(f.rpc("tools/list", "").Result, &got); err != nil {
		t.Fatal(err)
	}
	var want struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal([]byte(marshal(map[string]any{"tools": askToolList})), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Tools, want.Tools) {
		t.Errorf("tools %v\nwant the ask's %v", toolNames(got.Tools), toolNames(want.Tools))
	}
	for _, name := range planToolNames {
		if !slices.Contains(toolNames(got.Tools), name) {
			t.Errorf("planning tool %s is not listed", name)
		}
	}
	var init struct {
		Instructions string `json:"instructions"`
	}
	if err := json.Unmarshal(f.rpc("initialize", `{}`).Result, &init); err != nil || init.Instructions != planInstructions {
		t.Errorf("instructions %q, %v; want the planning ones", init.Instructions, err)
	}
}

// toolNames are tools' names, in order.
func toolNames(tools []tool) []string {
	out := make([]string, len(tools))
	for i, tl := range tools {
		out[i] = tl.Name
	}
	return out
}

// TestPlanInstructionsPinsShortReplyRule: planInstructions tells the reply
// is at most two short lines and never a restatement of the plan or its
// choices, independently of the planInstructions constant itself.
func TestPlanInstructionsPinsShortReplyRule(t *testing.T) {
	const shortReplyRule = "Your answer is the request's reply, which Gordon records from your turn's text, " +
		"shown beside the plan: at most two short lines, never a restatement of the plan or its choices."
	if !strings.Contains(planInstructions, shortReplyRule) {
		t.Errorf("planInstructions %q does not contain the short-reply rule %q", planInstructions, shortReplyRule)
	}
}

// TestPlanningTokenRefusesEveryOtherAskTool: every ask tool but the ones
// it lists is refused at the call, by the token whatever its arguments,
// and stores no command: the lifecycle, approval, relay, field, thread,
// pull request, task and image build writes alike.
func TestPlanningTokenRefusesEveryOtherAskTool(t *testing.T) {
	f, plans, cmds := planningFixture(t)
	refused := []string{"start_task", "approve_subtasks", "reject_subtasks", "send_do", "close_task",
		"complete_task", "cancel_task", "restart_task", "delete_task", "set_agent", "set_resources", "set_account",
		"set_fix_suggestions", "edit_description", "add_note", "retract", "rereview", "merge_when_green", "run_steps",
		"create_subtasks", "create_subtask", "set_flag",
		"submit_image_build", "attach_image"}
	for name := range f.server.askRunners() {
		if !slices.Contains(planToolNames, name) && !slices.Contains(refused, name) {
			t.Errorf("ask tool %s is neither listed nor checked refused", name)
		}
	}
	for _, name := range refused {
		if got, want := f.callError(name, `{"text":"go","proposals":[1]}`), fmt.Sprintf(errPlanningRefused, name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if len(cmds.accepted) != 0 || len(plans.writes) != 0 {
		t.Errorf("commands %+v, plans %+v; want none", cmds.accepted, plans.writes)
	}
}

// TestPlanningTokenMovesItsTask: move_task queues the move of the planned
// task under its request_id, as an ask's would, carrying the planning
// request (so Gordon re-plans the task in its new project); the move's own
// refusals (an unconfigured project, a task neither its own nor a
// subtask it created) hold, nothing queued.
func TestPlanningTokenMovesItsTask(t *testing.T) {
	f, _, cmds := planningFixture(t)
	f.server.reads.Projects = func(name string) bool { return name == "dummy" }
	for args, want := range map[string]string{
		`{"project":"nowhere"}`:            `project "nowhere" is not configured in Gordon`,
		`{"project":"dummy","task_id":12}`: "task 12 is neither your task nor a subtask you created",
	} {
		if got := f.callError(ToolMoveTask, args); got != want {
			t.Errorf("%s: %q, want %q", args, got, want)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Fatalf("refused moves queued %+v", cmds.accepted)
	}
	if a := accepted(t, f.call(ToolMoveTask, `{"project":"dummy","request_id":"mine"}`)); a.TaskID != ownTask || a.Duplicate {
		t.Fatalf("answer %+v", a)
	}
	want := []event.Command{{Key: "mcp-move_task-mine", Task: ownTask, Name: event.CommandMove, Project: "dummy",
		PlanRequest: planRequestKey}}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Errorf("commands %+v, want %+v", cmds.accepted, want)
	}
}

// TestPlanningRulesTellAMisfiledTaskIsMoved: the planning prompt and the
// planning token's instructions both tell the planner to move a misfiled
// task and propose no plan, and the refusal of every other tool names
// move_task among what planning may do.
func TestPlanningRulesTellAMisfiledTaskIsMoved(t *testing.T) {
	const rule = "When the task was filed in the wrong project, move it with move_task and propose no plan: " +
		"Gordon then plans it again in that project's Session, once per Plan Now, with the owner's text; your reply only says where it moved."
	for name, text := range map[string]string{"prompt": route.PlanNowPrompt, "instructions": planInstructions} {
		if !strings.Contains(text, rule) {
			t.Errorf("planning %s %q lack the move rule", name, text)
		}
	}
	const refusal = "a planning request only reads, moves a misfiled task (move_task), files and relates tasks " +
		"the owner asks for (create_task, set_relation) and proposes the task's plan (propose_plan): set_flag is " +
		"not available to it; the owner approves the plan and starts the work"
	f, _, _ := planningFixture(t)
	if got := f.callError(ToolSetFlag, `{"flag":"local","value":true}`); got != refusal {
		t.Errorf("refusal %q, want %q", got, refusal)
	}
}

// TestPlanningTokenFilesAndRelatesTasks: create_task files a task related
// to the planned one and set_relation relates two tasks, as an ask's
// would: the owner may ask a Plan Now for a prerequisite and its blocking.
func TestPlanningTokenFilesAndRelatesTasks(t *testing.T) {
	f, _, cmds := planningFixture(t)
	f.server.reads.Projects = func(name string) bool { return name == "dummy" }
	if r := f.call(ToolCreateTask, `{"project":"dummy","title":"Prerequisite","request_id":"pre"}`); r.IsError {
		t.Fatalf("create_task: %+v", r)
	}
	if a := accepted(t, f.call(ToolSetRelation, `{"kind":"blocked_by","other_task_id":8,"request_id":"rel"}`)); a.TaskID != ownTask {
		t.Fatalf("set_relation: answer %+v", a)
	}
	want := []event.Command{
		{Key: store.AgentFiledTaskKey(ToolCreateTask, ownTask, "pre"), Name: event.CommandCreateTask, Project: "dummy",
			NewTask: &event.CommandNewTask{Title: "Prerequisite", Mode: event.NewTaskDo,
				Relations: []event.CommandRelation{{Kind: event.RelationRelated, Other: ownTask}}}},
		{Key: "mcp-set_relation-rel", Task: ownTask, Name: event.CommandSetRelation,
			Relation: &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 8}},
	}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Errorf("commands %+v\nwant %+v", cmds.accepted, want)
	}
}

// TestPlanningRulesTellATaskIsFiledWhenAsked: the planning prompt and the
// planning token's instructions both tell the planner to file and relate
// a task the owner's text asks for.
func TestPlanningRulesTellATaskIsFiledWhenAsked(t *testing.T) {
	const rule = "When the owner's text asks for another task, file it with create_task and relate it with " +
		"set_relation, once list_relations shows it, as blocked_by or blocking as asked."
	for name, text := range map[string]string{"prompt": route.PlanNowPrompt, "instructions": planInstructions} {
		if !strings.Contains(text, rule) {
			t.Errorf("planning %s %q lack the create rule", name, text)
		}
	}
}

// TestPlanningTokenProposesItsPlan: propose_plan writes the asked task's
// plan under the token's request, as the ask's agent.
func TestPlanningTokenProposesItsPlan(t *testing.T) {
	f, plans, _ := planningFixture(t)
	r := f.call(ToolProposePlan, `{"title":"Plan","brief":"B","task":{}}`)
	if r.IsError {
		t.Fatalf("result %+v", r)
	}
	if len(plans.writes) != 1 || plans.writes[0].task != ownTask || plans.writes[0].by != askAgent ||
		!reflect.DeepEqual(plans.requests, []string{planRequestKey}) {
		t.Errorf("writes %+v, requests %v", plans.writes, plans.requests)
	}
}

// TestPlanningTokenProposesNoOtherTasksPlan: a planning request proposes
// its own task's plan only.
func TestPlanningTokenProposesNoOtherTasksPlan(t *testing.T) {
	f, plans, _ := planningFixture(t)
	got := f.callError(ToolProposePlan, `{"task_id":8,"title":"Plan","brief":"B","task":{}}`)
	if want := fmt.Sprintf(errPlanOtherTask, ownTask); got != want || len(plans.requests) != 0 {
		t.Errorf("%q, requests %v; want %q and no write", got, plans.requests, want)
	}
}

// TestPlanningTokenRefusedOnceSuperseded: a request no longer pending
// (cancelled, superseded, answered, closed) proposes no plan.
func TestPlanningTokenRefusedOnceSuperseded(t *testing.T) {
	f, plans, _ := planningFixture(t)
	plans.err = store.ErrPlanningSuperseded
	got := f.callError(ToolProposePlan, `{"title":"Plan","brief":"B","task":{}}`)
	if want := fmt.Sprintf(errPlanSuperseded, ownTask); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// TestAskTokenProposesWithoutARequest: an ordinary ask keeps
// propose_plan, under no planning request, and its other tools.
func TestAskTokenProposesWithoutARequest(t *testing.T) {
	f, plans := planFixture(t)
	if r := f.call(ToolProposePlan, `{"title":"Plan","brief":"B","task":{}}`); r.IsError {
		t.Fatalf("result %+v", r)
	}
	if !reflect.DeepEqual(plans.requests, []string{""}) {
		t.Errorf("requests %q, want an ordinary ask's", plans.requests)
	}
}
