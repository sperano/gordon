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

// planningMoveKey is a planning Session's move_task command key, and
// planningMoveAction the key of the move-task action it queues.
const (
	planningMoveKey    = event.AgentKeyPrefix + "move_task-r1"
	planningMoveAction = "move-task:task/5:142:" + planningMoveKey
)

// decidePlanningMove decides a move to dummy sent by the planning
// Session of request, on an agent's row (Gordon's MCP server's).
func decidePlanningMove(t *testing.T, request string, st route.State, led replay.Ledger) route.Decision {
	t.Helper()
	c := event.Command{Key: planningMoveKey, Task: 5, Name: event.CommandMove, Project: "dummy",
		PlanRequest: request}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	d := event.Delivery{Source: event.SourceCommand, Body: raw,
		Headers: map[string]string{event.AgentCommandHeader: "mcp"}}
	return router().DecideAuthenticated(d, st, led)
}

// movePlanningState is task 5's fresh state with its latest request
// request in state.
func movePlanningState(request, state string) route.State {
	st := planningState(state)
	st.Planning.Request = request
	return st
}

// TestPlanningMoveLinksItsRequest: a move sent by the planning Session
// of the task's latest request, still open (pending or answered), moves
// the task and links the request to its move-task action, so the move,
// once made, re-plans the task; the move stops no plan run (the one
// sending it ends on its own) and changes no status.
func TestPlanningMoveLinksItsRequest(t *testing.T) {
	plan := replay.Ledger{Runs: []route.RunRecord{activePlanRun}}
	for _, state := range route.PlanningOpen {
		t.Run(state, func(t *testing.T) {
			d := decidePlanningMove(t, "web-r1", movePlanningState("web-r1", state), plan)
			if len(d.Families) != 1 {
				t.Fatalf("families %+v, want the move's alone", d.Families)
			}
			expectFamily(t, d.Families[0], run.TaskCommand, route.Act, "")
			if got := keys(d.Families[0].Actions); !reflect.DeepEqual(got, []string{planningMoveAction}) {
				t.Errorf("actions %v, want the move", got)
			}
			want := &route.PlanningChange{Task: 5, Request: "web-r1", Move: planningMoveAction}
			if !reflect.DeepEqual(d.Planning, want) {
				t.Errorf("planning %+v, want %+v", d.Planning, want)
			}
			if d.StatusChange != nil {
				t.Errorf("status %+v, want none", d.StatusChange)
			}
		})
	}
}

// TestPlanningMoveLinksNothingOnceEnded: a planning Session's move whose
// request is no longer the task's open latest one (ended by the owner,
// failed, replaced by a newer one, or unread) still moves the task, but
// links nothing: the move re-plans nothing.
func TestPlanningMoveLinksNothingOnceEnded(t *testing.T) {
	unread := movePlanningState("web-r1", route.PlanningActive)
	unread.Planning = nil
	for name, st := range map[string]route.State{
		"superseded": movePlanningState("web-r1", route.PlanningSuperseded),
		"failed":     movePlanningState("web-r1", route.PlanningFailed),
		"replaced":   movePlanningState("web-r2", route.PlanningActive),
		"unread":     unread,
	} {
		t.Run(name, func(t *testing.T) {
			d := decidePlanningMove(t, "web-r1", st, replay.Ledger{})
			if len(d.Families) != 1 {
				t.Fatalf("families %+v, want the move's alone", d.Families)
			}
			expectFamily(t, d.Families[0], run.TaskCommand, route.Act, "")
			if d.Planning != nil {
				t.Errorf("planning %+v, want none", d.Planning)
			}
		})
	}
}

// TestMoveWithoutPlanRequestLinksNothing: a move with no planning
// request (the owner's, or a task agent's) leaves an open request alone,
// as before.
func TestMoveWithoutPlanRequestLinksNothing(t *testing.T) {
	d := decidePlanningMove(t, "", movePlanningState("web-r1", route.PlanningActive), replay.Ledger{})
	expectFamily(t, d.Families[0], run.TaskCommand, route.Act, "")
	if d.Planning != nil {
		t.Errorf("planning %+v, want none", d.Planning)
	}
}

// TestRefusedPlanningMoveLinksNothing: a planning Session's move the
// router refuses (an open pull request) writes no planning link.
func TestRefusedPlanningMoveLinksNothing(t *testing.T) {
	st := movePlanningState("web-r1", route.PlanningActive)
	st.PullRequest = &event.PullRequest{Number: 3, State: event.PullRequestOpen}
	d := decidePlanningMove(t, "web-r1", st, replay.Ledger{})
	expectFamily(t, d.Families[0], run.TaskCommand, route.Ignore, route.ReasonPROpen)
	if d.Planning != nil {
		t.Errorf("planning %+v, want none", d.Planning)
	}
}

// TestReplanMoveLinksNothing: a move sent by the Session of Gordon's own
// re-plan (a gordon-replan- request), still open, moves the task again
// but links nothing, so it queues no further re-plan: each owner's
// plan-now re-plans once, however the Sessions disagree on the project.
func TestReplanMoveLinksNothing(t *testing.T) {
	replan := event.ReplanCommand(5, "move-task:task/5:142:mcp-move_task-r0", "").Key
	for _, state := range route.PlanningOpen {
		t.Run(state, func(t *testing.T) {
			d := decidePlanningMove(t, replan, movePlanningState(replan, state), replay.Ledger{})
			if len(d.Families) != 1 {
				t.Fatalf("families %+v, want the move's alone", d.Families)
			}
			expectFamily(t, d.Families[0], run.TaskCommand, route.Act, "")
			if got := keys(d.Families[0].Actions); !reflect.DeepEqual(got, []string{planningMoveAction}) {
				t.Errorf("actions %v, want the move", got)
			}
			if d.Planning != nil {
				t.Errorf("planning %+v, want none", d.Planning)
			}
		})
	}
}
