package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// planWrite is one ProposePlan call.
type planWrite struct {
	task int64
	rev  route.PlanRevision
	by   string
}

// fakePlans records the proposals and numbers them, or answers err;
// requests are each call's planning request, in order.
type fakePlans struct {
	writes   []planWrite
	requests []string
	err      error
	// ended reports every planning request no longer pending; pendErr
	// fails the read.
	ended   bool
	pendErr error
}

func (f *fakePlans) PlanningPending(context.Context, int64, string) (bool, error) {
	return !f.ended, f.pendErr
}

func (f *fakePlans) ProposePlan(_ context.Context, task int64, rev route.PlanRevision, by, request string) (int, error) {
	f.requests = append(f.requests, request)
	if f.err != nil {
		return 0, f.err
	}
	f.writes = append(f.writes, planWrite{task, rev, by})
	return len(f.writes), nil
}

// planFixture is the fixture with a plan writer, rosterRouting's roster
// (default agent claude-opus, whose runner accepts low and high) and an
// ask token naming its agent.
func planFixture(t *testing.T) (*fixture, *fakePlans) {
	t.Helper()
	f := newFixture(t)
	plans := &fakePlans{}
	f.server = New(keyring(t), Reads{Store: f.store, Asks: liveAsks(), Plans: plans}, "abc123",
		func(tool, result string) { f.observed = append(f.observed, tool+"/"+result) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	withRoster(f, rosterDispatch(), &fakeRosterSettings{})
	f.token = askAsToken(t)
	return f, plans
}

func TestProposePlanWritesATaskPlanAsTheAsk(t *testing.T) {
	f, plans := planFixture(t)
	r := f.call(ToolProposePlan, `{"title":"Plan","brief":"Do *it*","outcome":"O","scope":"S","exclusions":["x"],
		"acceptance_criteria":["a","b"],"assumptions":["s"],"open_questions":["q"],
		"task":{"agent":"codex","cores":"4","memory":"16","rationale":"why"}}`)
	var got PlanProposed
	if err := json.Unmarshal(r.StructuredContent, &got); r.IsError || err != nil {
		t.Fatalf("result %+v, %v", r, err)
	}
	if got != (PlanProposed{TaskID: 7, Revision: 1}) {
		t.Errorf("answer %+v", got)
	}
	want := []planWrite{{7, route.PlanRevision{Title: "Plan", Brief: "Do *it*", Outcome: "O", Scope: "S",
		Exclusions: []string{"x"}, Acceptance: []string{"a", "b"}, Assumptions: []string{"s"}, Questions: []string{"q"},
		Shape: route.PlanShapeTask, Task: route.PlanChoices{Agent: "codex", Cores: "4", Memory: "16"},
		Rationale: "why"}, askAgent}}
	if !reflect.DeepEqual(plans.writes, want) {
		t.Errorf("writes %+v, want %+v", plans.writes, want)
	}
}

func TestProposePlanWritesAChildrenPlan(t *testing.T) {
	f, plans := planFixture(t)
	r := f.call(ToolProposePlan, `{"task_id":8,"title":"Split","brief":"B","children":[
		{"title":"A","brief":"a","agent":"claude-sonnet","effort":"low"},
		{"title":"B","blocked_by":[0]},{"title":"C","cores":"2","blocked_by":[0,1]}]}`)
	if r.IsError {
		t.Fatalf("result %+v", r)
	}
	want := []planWrite{{8, route.PlanRevision{Title: "Split", Brief: "B", Shape: route.PlanShapeChildren,
		Children: []route.PlanChild{
			{Title: "A", Brief: "a", PlanChoices: route.PlanChoices{Agent: "claude-sonnet", Effort: "low"}},
			{Title: "B", BlockedBy: []int{0}},
			{Title: "C", PlanChoices: route.PlanChoices{Cores: "2"}, BlockedBy: []int{0, 1}},
		}}, askAgent}}
	if !reflect.DeepEqual(plans.writes, want) {
		t.Errorf("writes %+v, want %+v", plans.writes, want)
	}
}

func TestProposePlanRefusesBadArguments(t *testing.T) {
	long := strings.Repeat("x", event.MaxSubtaskTitle+1)
	nine := strings.Repeat(`{"title":"c"},`, event.MaxSubtasksPerCommand) + `{"title":"c"}`
	items := `"` + strings.Repeat(`a","`, MaxPlanListItems) + `a"`
	cases := []struct{ name, args, want string }{
		{"no title", `{"brief":"b","task":{}}`, "title is required"},
		{"blank title", `{"title":" ","brief":"b","task":{}}`, "title is required"},
		{"long title", `{"title":"` + long + `","brief":"b","task":{}}`, "title is over 250 bytes"},
		{"no brief", `{"title":"t","task":{}}`, "brief is required"},
		{"nul brief", `{"title":"t","brief":"a\u0000b","task":{}}`, "brief must be UTF-8 text without NUL"},
		{"blank item", `{"title":"t","brief":"b","assumptions":["a"," "],"task":{}}`, "assumptions[1] is required"},
		{"too many items", `{"title":"t","brief":"b","open_questions":[` + items + `],"task":{}}`,
			"open_questions takes at most 32 items"},
		{"neither shape", `{"title":"t","brief":"b"}`, errPlanShape},
		{"both shapes", `{"title":"t","brief":"b","task":{},"children":[{"title":"c"}]}`, errPlanShape},
		{"no children", `{"title":"t","brief":"b","children":[]}`, "children takes 1 to 8 subtasks"},
		{"too many children", `{"title":"t","brief":"b","children":[` + nine + `]}`, "children takes 1 to 8 subtasks"},
		{"child without title", `{"title":"t","brief":"b","children":[{"title":"c"},{"brief":"x"}]}`,
			"children[1].title is required"},
		{"forward blocked_by", `{"title":"t","brief":"b","children":[{"title":"c","blocked_by":[0]}]}`,
			"children[0].blocked_by 0: a child waits only for an earlier one"},
		{"negative blocked_by", `{"title":"t","brief":"b","children":[{"title":"c"},{"title":"d","blocked_by":[-1]}]}`,
			"children[1].blocked_by -1: a child waits only for an earlier one"},
		{"duplicate blocked_by", `{"title":"t","brief":"b","children":[{"title":"c"},{"title":"d","blocked_by":[0,0]}]}`,
			"children[1].blocked_by 0 is named twice"},
		{"unknown field", `{"title":"t","brief":"b","task":{},"request_id":"r"}`,
			`invalid arguments: json: unknown field "request_id"`},
	}
	for _, c := range cases {
		f, plans := planFixture(t)
		a := f.rpc("tools/call", `{"name":"propose_plan","arguments":`+c.args+`}`)
		if a.Error == nil || a.Error.Message != c.want {
			t.Errorf("%s: %+v, want %q", c.name, a.Error, c.want)
		}
		if len(plans.writes) != 0 {
			t.Errorf("%s: writes %+v, want none", c.name, plans.writes)
		}
	}
}

func TestProposePlanRefusesUnconfiguredChoices(t *testing.T) {
	cases := []struct{ name, shape, want string }{
		{"agent", `"task":{"agent":"gpt-9"}`, `task.agent "gpt-9" is not a configured agent (list_agents)`},
		{"effort of the agent's runner", `"task":{"agent":"codex","effort":"low"}`,
			`task.effort "low" is not accepted by agent codex's runner (list_agents)`},
		{"effort of the default agent", `"task":{"effort":"max"}`,
			`task.effort "max" is not accepted by the default agent claude-opus's runner (list_agents)`},
		{"cores", `"task":{"cores":"64"}`, `task.cores "64" is not a configured cores choice (list_agents)`},
		{"memory", `"task":{"memory":"1"}`, `task.memory "1" is not a configured memory choice (list_agents)`},
		{"child agent", `"children":[{"title":"a"},{"title":"b","agent":"nope"}]`,
			`children[1].agent "nope" is not a configured agent (list_agents)`},
		{"child effort", `"children":[{"title":"a","agent":"codex","effort":"low"}]`,
			`children[0].effort "low" is not accepted by agent codex's runner (list_agents)`},
		{"child cores", `"children":[{"title":"a","cores":"9"}]`,
			`children[0].cores "9" is not a configured cores choice (list_agents)`},
		{"child memory", `"children":[{"title":"a","memory":"9"}]`,
			`children[0].memory "9" is not a configured memory choice (list_agents)`},
	}
	for _, c := range cases {
		f, plans := planFixture(t)
		args := `{"title":"t","brief":"b",` + c.shape + `}`
		if a := f.rpc("tools/call", `{"name":"propose_plan","arguments":`+args+`}`); a.Error == nil || a.Error.Message != c.want {
			t.Errorf("%s: %+v, want %q", c.name, a.Error, c.want)
		}
		if len(plans.writes) != 0 {
			t.Errorf("%s: writes %+v, want none", c.name, plans.writes)
		}
	}
}

// TestProposePlanChecksAnEffortWithoutAgentAgainstTheSettingsDefault: the
// project settings' default agent decides whose runner takes the effort.
func TestProposePlanChecksAnEffortWithoutAgentAgainstTheSettingsDefault(t *testing.T) {
	f, plans := planFixture(t)
	withRoster(f, rosterDispatch(), &fakeRosterSettings{
		rows: map[string]store.ProjectSettings{"gordon": {DefaultAgent: "codex"}}})
	want := `task.effort "low" is not accepted by the default agent codex's runner (list_agents)`
	a := f.rpc("tools/call", `{"name":"propose_plan","arguments":{"title":"t","brief":"b","task":{"effort":"low"}}}`)
	if a.Error == nil || a.Error.Message != want {
		t.Errorf("got %+v, want %q", a.Error, want)
	}
	if len(plans.writes) != 0 {
		t.Errorf("writes %+v", plans.writes)
	}
}

// TestProposePlanChecksAnEffortAgainstTheGlobalAgent: without a settings
// row, the global implementation agent decides whose runner takes the
// effort.
func TestProposePlanChecksAnEffortAgainstTheGlobalAgent(t *testing.T) {
	f, plans := planFixture(t)
	withRoster(f, rosterDispatch(), &fakeRosterSettings{global: "codex"})
	want := `task.effort "low" is not accepted by the default agent codex's runner (list_agents)`
	a := f.rpc("tools/call", `{"name":"propose_plan","arguments":{"title":"t","brief":"b","task":{"effort":"low"}}}`)
	if a.Error == nil || a.Error.Message != want {
		t.Errorf("got %+v, want %q", a.Error, want)
	}
	if len(plans.writes) != 0 {
		t.Errorf("writes %+v", plans.writes)
	}
}

func TestProposePlanChoicesNeedTheRosterAndSettings(t *testing.T) {
	f, _ := planFixture(t)
	f.server.reads.Roster = nil
	if got := f.callError(ToolProposePlan, `{"title":"t","brief":"b","task":{"agent":"codex"}}`); got != errPlanUnavailRos {
		t.Errorf("no roster: %q", got)
	}
	if got := f.observed[len(f.observed)-1]; got != ToolProposePlan+"/"+ResultUnavailable {
		t.Errorf("observed %q", got)
	}
	f, plans := planFixture(t)
	withRoster(f, rosterDispatch(), &fakeRosterSettings{agentsErr: errors.New("down")})
	if got := f.callError(ToolProposePlan, `{"title":"t","brief":"b","task":{"effort":"low"}}`); got != "agent defaults unavailable, retry later" {
		t.Errorf("settings down: %q", got)
	}
	f.server.reads.Roster = nil
	if r := f.call(ToolProposePlan, `{"title":"t","brief":"b","task":{"rationale":"r"}}`); r.IsError || len(plans.writes) != 1 {
		t.Errorf("no choices need no roster: %+v, writes %+v", r, plans.writes)
	}
}

func TestProposePlanMapsStoreErrors(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		want   string
		result string
	}{
		{"archived", store.ErrTaskArchived, "task 7 is archived (read-only): its plan is not proposed", ResultRefused},
		{"closed", store.ErrPlanTaskClosed, "task 7 is done or closed: its plan is not proposed", ResultRefused},
		{"not do", store.ErrNotDoTask, "task 7 is not a do task: a plan is implemented by do runs", ResultRefused},
		{"approved", store.ErrPlanApproved,
			"task 7's plan is approved already: a revision cannot follow the approved one", ResultRefused},
		{"limit", store.ErrPlanLimit,
			"task 7's plan has its 32 revisions: the owner approves or keeps one of them", ResultRefused},
		{"gone", store.ErrNoTask, "task 7 not found", ResultNotFound},
		{"failed", errors.New("pool closed"), "task plan unavailable, retry later", ResultUnavailable},
	}
	for _, c := range cases {
		f, plans := planFixture(t)
		plans.err = c.err
		if got := f.callError(ToolProposePlan, `{"title":"t","brief":"b","task":{}}`); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if got := f.observed[len(f.observed)-1]; got != ToolProposePlan+"/"+c.result {
			t.Errorf("%s: observed %q, want %s", c.name, got, c.result)
		}
	}
}

func TestProposePlanNeedsAnAskNamingItsAgent(t *testing.T) {
	f, plans := planFixture(t)
	k := keyring(t)
	f.token = askToken(t, ownTask)
	if got := f.callError(ToolProposePlan, `{"title":"t","brief":"b","task":{}}`); got != errNotAsk {
		t.Errorf("ask without agent: %q, want %q", got, errNotAsk)
	}
	f.token = k.Mint(ownTask)
	if a := f.rpc("tools/call", `{"name":"propose_plan","arguments":{"title":"t","brief":"b","task":{}}}`); a.Error == nil ||
		a.Error.Message != "unknown tool: propose_plan" {
		t.Errorf("task token: %+v, want unknown tool", a)
	}
	if len(plans.writes) != 0 {
		t.Errorf("writes %+v, want none", plans.writes)
	}
	bare := newFixture(t)
	bare.token = askAsToken(t)
	if got, want := bare.callError(ToolProposePlan, `{"title":"t","brief":"b","task":{}}`), "plan proposals unavailable here"; got != want {
		t.Errorf("without writer: %q, want %q", got, want)
	}
}

func TestProposePlanDefinition(t *testing.T) {
	tl := toolNamed(askToolList, ToolProposePlan)
	props := tl.InputSchema["properties"].(map[string]any)
	for _, name := range []string{"task_id", "title", "brief", "outcome", "scope", "exclusions", "acceptance_criteria",
		"assumptions", "open_questions", "task", "children"} {
		if props[name] == nil {
			t.Errorf("property %s missing", name)
		}
	}
	if got := tl.InputSchema["required"]; !reflect.DeepEqual(got, []string{"title", "brief"}) {
		t.Errorf("required %v", got)
	}
	if tl.InputSchema["additionalProperties"] != false {
		t.Error("additionalProperties is not false")
	}
	if !strings.Contains(tl.Description, "It starts and creates nothing") {
		t.Errorf("description %q", tl.Description)
	}
	refusal := fmt.Sprintf("or a revision past %d per task.", store.MaxPlanRevisionsPerTask)
	if !strings.Contains(tl.Description, "Refused for an archived or closed task, a non-do task, an approved plan, "+refusal) {
		t.Errorf("description %q lacks the refusal clause", tl.Description)
	}
}
