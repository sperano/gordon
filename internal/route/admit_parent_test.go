package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// parentRunning is a decision changing admitParent to running with fds.
func parentRunning(fds ...route.FamilyDecision) route.Decision {
	return route.Decision{
		Families:     fds,
		StatusChange: &route.StatusChange{TaskID: admitParent, Status: route.StatusRunning},
	}
}

func TestKeepParentIdle(t *testing.T) {
	nodes := []int64{41, 42}
	waiting := admitFamily(run.TaskSubtasks, true, nodes)
	started := admitFamily(run.TaskSubtasks, true, nodes, 41)
	inFlight := admitFamily(run.TaskSubtasks, true, nodes)
	inFlight.Schedule.Nodes[0].State = route.NodeInFlight
	otherParent := admitFamily(run.TaskSubtasks, true, nodes)
	otherParent.Schedule.Parent = admitParent + 1
	chain := admitFamily(run.TaskChain, true, nodes)
	dispatch := route.FamilyDecision{Family: run.TaskCommand, Outcome: route.Dispatch}
	noSchedule := route.FamilyDecision{Family: run.TaskSubtasks}
	notRunning := parentRunning(waiting)
	notRunning.StatusChange.Status = route.StatusReview
	for _, c := range []struct {
		name string
		dec  route.Decision
		keep bool
	}{
		{"nothing admitted and none in flight drops running", parentRunning(waiting), false},
		{"a start admitted keeps running", parentRunning(started), true},
		{"a subtask in flight keeps running", parentRunning(inFlight), true},
		{"a dispatched run keeps running", parentRunning(waiting, dispatch), true},
		{"another parent's schedule keeps running", parentRunning(otherParent), true},
		{"a chain's schedule keeps running", parentRunning(chain), true},
		{"a subtasks family without a schedule keeps running", parentRunning(noSchedule), true},
		{"a status other than running is kept", notRunning, true},
	} {
		dec := c.dec
		route.KeepParentIdle(&dec)
		if kept := dec.StatusChange != nil; kept != c.keep {
			t.Errorf("%s: status change kept = %v, want %v", c.name, kept, c.keep)
		}
	}
	none := route.Decision{}
	route.KeepParentIdle(&none)
	if none.StatusChange != nil {
		t.Errorf("no status change became %+v", none.StatusChange)
	}
}

func TestHandledElsewhere(t *testing.T) {
	act := action.New(action.SubmitTask, action.KelosTask(route.KelosNamespace, "r"), "")
	fd := admitFamily(run.TaskChain, true, []int64{41}, 41)
	fd.Outcome, fd.Reason = route.Dispatch, customReason
	fd.Runs, fd.Actions = []route.Run{startRunOf(run.TaskImplement, 41)}, []action.Action{act}
	dec := route.Decision{
		Outcome:      route.Dispatch,
		Reason:       customReason,
		Families:     []route.FamilyDecision{fd},
		StatusChange: &route.StatusChange{TaskID: admitParent, Status: route.StatusRunning},
		Subtasks:     &route.SubtaskWrites{},
	}
	got := route.HandledElsewhere(dec)
	if got.Outcome != route.Duplicate || got.Reason != route.ReasonRequestHandled ||
		got.StatusChange != nil || got.Subtasks != nil {
		t.Errorf("decision = %+v, want a duplicate %q with no status or subtask write", got, route.ReasonRequestHandled)
	}
	g := got.Families[0]
	if g.Outcome != route.Duplicate || g.Reason != route.ReasonRequestHandled ||
		g.Runs != nil || g.Actions != nil || g.Starts != nil || g.Schedule != fd.Schedule {
		t.Errorf("family = %+v, want a duplicate %q with no run, action or start, its schedule kept", g, route.ReasonRequestHandled)
	}
	if dec.Families[0].Outcome != route.Dispatch || len(dec.Families[0].Runs) != 1 {
		t.Errorf("the caller's families changed: %+v", dec.Families[0])
	}
}
