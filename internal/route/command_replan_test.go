package route_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// replanMove is the move-task action key a re-plan is keyed by.
const replanMove = "move-task:task/5:136:mcp-move_task-r1"

// decideReplan decides Gordon's re-plan of task 5, moved by its planning
// Session, on its synthetic row, with the owner's text.
func decideReplan(t *testing.T, r route.Router, st route.State, led replay.Ledger) (route.Decision, event.Command) {
	t.Helper()
	c := event.ReplanCommand(5, replanMove, "Keep the CLI in English.")
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	d := event.Delivery{Source: event.SourceCommand, Body: raw,
		Headers: map[string]string{event.SyntheticHeader: "replan"}}
	return r.DecideAuthenticated(d, st, led), c
}

// TestReplanAsksTheNewProjectsSession: Gordon's re-plan of a task whose
// request its move superseded asks the Session of the project the fresh
// task is in now, with the owner's text, and records the new request; the
// task stays in the backlog.
func TestReplanAsksTheNewProjectsSession(t *testing.T) {
	st := planningState(route.PlanningSuperseded)
	d, c := decideReplan(t, planningRouter(), st, rowStatus(route.StatusBacklog))
	expectFamily(t, d.Families[0], run.TaskCommand, route.Act, "")
	want := []string{"ask-session:kelos-session/kelos-agents/ask-sillage:5/" + c.Key}
	if got := keys(d.Families[0].Actions); !reflect.DeepEqual(got, want) {
		t.Fatalf("actions %v, want %v", got, want)
	}
	wantSpec := route.AskSpec{Task: 5, Project: "sillage", Title: "Italian", Text: "Keep the CLI in English.",
		Variant: "claude-sonnet", TurnTimeoutSeconds: 120, PlanRequest: c.Key}
	if spec := askSpecOf(t, d.Families[0].Actions[0].Detail); spec != wantSpec {
		t.Errorf("spec %+v, want %+v", spec, wantSpec)
	}
	wantPlanning := &route.PlanningChange{Task: 5, Request: c.Key, Text: "Keep the CLI in English."}
	if !reflect.DeepEqual(d.Planning, wantPlanning) {
		t.Errorf("planning %+v, want %+v", d.Planning, wantPlanning)
	}
	if d.StatusChange != nil {
		t.Errorf("status %+v, want none", d.StatusChange)
	}
}

// TestReplanReplacesAnAnsweredRequest: a request its Session answered
// before the move was made (the task waiting on the owner) is replaced by
// the re-plan, the task back in the backlog.
func TestReplanReplacesAnAnsweredRequest(t *testing.T) {
	d, c := decideReplan(t, planningRouter(), planningState(route.PlanningNeedsAnswer),
		rowStatus(route.StatusWaitingOnYou))
	expectFamily(t, d.Families[0], run.TaskCommand, route.Act, "")
	if !reflect.DeepEqual(d.StatusChange, backToBacklog) {
		t.Errorf("status %+v, want %+v", d.StatusChange, backToBacklog)
	}
	if d.Planning == nil || d.Planning.Request != c.Key {
		t.Errorf("planning %+v, want the re-plan's request", d.Planning)
	}
}

// TestReplanRefusedWithoutAnAskLane: a re-plan of a task moved to a
// project without an ask Session is refused as the owner's plan-now
// would be, nothing queued.
func TestReplanRefusedWithoutAnAskLane(t *testing.T) {
	d, _ := decideReplan(t, router(), planningState(route.PlanningSuperseded), rowStatus(route.StatusBacklog))
	expectFamily(t, d.Families[0], run.TaskCommand, route.Ignore, route.ReasonAskOff)
	if len(d.Families[0].Actions) != 0 || d.Planning != nil {
		t.Errorf("decision %+v writes", d)
	}
}
