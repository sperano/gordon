package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// TestCommandCreateTaskPlanNow: a plan-now task is a do task, even in a
// project whose default mode is ask, followed by its planning request
// carrying its description (its title without one).
func TestCommandCreateTaskPlanNow(t *testing.T) {
	askDefault := route.State{Defaults: &route.ProjectDefaults{Agent: "claude-fable", Mode: "ask"}}
	for _, c := range []struct {
		name    string
		st      route.State
		nt      event.CommandNewTask
		message string
	}{
		{"with a description", sillageDefaults(),
			event.CommandNewTask{Title: "Italian", Description: "let's translate gordon", PlanNow: true},
			"let's translate gordon"},
		{"without one", sillageDefaults(), event.CommandNewTask{Title: "Italian", PlanNow: true}, "Italian"},
		{"a project defaulting to ask", askDefault, event.CommandNewTask{Title: "Italian", PlanNow: true}, "Italian"},
	} {
		t.Run(c.name, func(t *testing.T) {
			spec := createSpec(t, askRouter(askSillage).DecideAuthenticated(createCmd(t, "sillage", c.nt), c.st,
				replay.Ledger{}))
			if spec.Mode != event.NewTaskDo || spec.Then != route.ThenPlanNow || spec.Message != c.message {
				t.Errorf("mode %q then %q message %q, want do %q %q", spec.Mode, spec.Then, spec.Message,
					route.ThenPlanNow, c.message)
			}
		})
	}
}

// TestCommandCreateTaskPlanNowWithoutALane: a plan-now task needs its
// project's ask Session.
func TestCommandCreateTaskPlanNowWithoutALane(t *testing.T) {
	nt := event.CommandNewTask{Title: "Italian", PlanNow: true}
	d := router().DecideAuthenticated(createCmd(t, "sillage", nt), sillageDefaults(), replay.Ledger{})
	if len(d.Families) != 1 || d.Families[0].Outcome != route.Reject || d.Families[0].Reason != route.ReasonAskOff ||
		len(d.Families[0].Actions) != 0 {
		t.Fatalf("decision %+v, want rejected %s with no action", d, route.ReasonAskOff)
	}
}
