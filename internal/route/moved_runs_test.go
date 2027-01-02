package route_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// movedRun is a finished implementation run of task 5 submitted in the
// wiki project: the run of an agent that moved the task to sillage, its
// current project.
func movedRun() route.RunRecord {
	r := finishedRun()
	r.Name, r.Project = "grdn-5-wiki-impl-opus", "wiki"
	return r
}

// projectRun is a finished implementation run of task 5 in sillage, its
// current project.
func projectRun() route.RunRecord {
	r := finishedRun()
	r.Project = "sillage"
	return r
}

// TestMovedRun: a finished run counts as moved only when it names a
// project other than the task's; a live run, or one with no project,
// never does.
func TestMovedRun(t *testing.T) {
	live := movedRun()
	live.Active = true
	unnamed := movedRun()
	unnamed.Project = ""
	for name, c := range map[string]struct {
		rec  route.RunRecord
		want bool
	}{
		"another project":     {movedRun(), true},
		"its project":         {projectRun(), false},
		"live elsewhere":      {live, false},
		"no project recorded": {unnamed, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := route.MovedRun(c.rec, "sillage"); got != c.want {
				t.Errorf("MovedRun = %v, want %v", got, c.want)
			}
		})
	}
}

// TestPlanNowOnAMovedTask: a task whose only runs of its work are moved
// runs is planned like a draft, from the backlog or from the waiting on
// the owner its move run left (back to the backlog); a plan run beside
// them changes nothing.
func TestPlanNowOnAMovedTask(t *testing.T) {
	plan := route.RunRecord{Name: "grdn-5-sillage-plan", Family: run.TaskPlan, TaskID: 5, Project: "sillage"}
	for name, c := range map[string]struct {
		led  replay.Ledger
		want *route.StatusChange
	}{
		"backlog":          {rowStatus(route.StatusBacklog, movedRun()), nil},
		"waiting":          {rowStatus(route.StatusWaitingOnYou, movedRun()), backToBacklog},
		"waiting, planned": {rowStatus(route.StatusWaitingOnYou, movedRun(), plan), backToBacklog},
	} {
		t.Run(name, func(t *testing.T) {
			d, fd := decideCmd(t, planningRouter(), planNow, planningState(""), c.led)
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []string{"ask-session:kelos-session/kelos-agents/ask-sillage:5/" + cmdKey}
			if got := keys(fd.Actions); !reflect.DeepEqual(got, want) {
				t.Errorf("actions %v, want %v", got, want)
			}
			if !reflect.DeepEqual(d.StatusChange, c.want) {
				t.Errorf("status %+v, want %+v", d.StatusChange, c.want)
			}
		})
	}
}

// TestPlanNowRefusedBesideAMovedRun: a run in the task's current
// project, or a live run of another project, still puts its work in
// progress, a moved run beside it or not.
func TestPlanNowRefusedBesideAMovedRun(t *testing.T) {
	live := movedRun()
	live.Active = true
	for name, led := range map[string]replay.Ledger{
		"backlog, a run here":  rowStatus(route.StatusBacklog, movedRun(), projectRun()),
		"waiting, a run here":  rowStatus(route.StatusWaitingOnYou, movedRun(), projectRun()),
		"a live run elsewhere": rowStatus(route.StatusWaitingOnYou, live),
	} {
		t.Run(name, func(t *testing.T) {
			d, fd := decideCmd(t, planningRouter(), planNow, planningState(""), led)
			expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonInProgress)
			if len(fd.Actions) != 0 || d.Planning != nil || d.StatusChange != nil {
				t.Errorf("actions %v, planning %+v, status %+v; want none", keys(fd.Actions), d.Planning, d.StatusChange)
			}
		})
	}
}

// TestApprovePlanOfAMovedTask: the plan of a task whose only run is a
// moved run is approved; a run in its project still refuses it.
func TestApprovePlanOfAMovedTask(t *testing.T) {
	st := planState(oneTaskPlan(route.PlanChoices{}))
	_, fd := decideCmd(t, planRouter(), approvePlan(2), st, rowStatus(route.StatusWaitingOnYou, movedRun()))
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if got := keys(fd.Actions); !reflect.DeepEqual(got, []string{"apply-plan:task/5:2"}) {
		t.Errorf("actions %v", got)
	}
	_, fd = decideCmd(t, planRouter(), approvePlan(2), st, rowStatus(route.StatusWaitingOnYou, movedRun(), projectRun()))
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonInProgress)
}

// TestHeldStartOfAMovedTask: the answered planning of a task whose only
// run is a moved run holds it as it holds a task never run: Dispatch
// starts it and Keep for later keeps its plan; a run in its project
// still refuses both.
func TestHeldStartOfAMovedTask(t *testing.T) {
	start := event.Command{Name: event.CommandStart}
	moved := rowStatus(route.StatusWaitingOnYou, movedRun())
	ran := rowStatus(route.StatusWaitingOnYou, movedRun(), projectRun())
	_, fd := decideCmd(t, planningRouter(), start, planningState(route.PlanningReady), moved)
	expectFamily(t, fd, run.TaskCommand, route.Dispatch, "")
	_, fd = decideCmd(t, planningRouter(), start, planningState(route.PlanningReady), ran)
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonInProgress)

	d, fd := decideCmd(t, planRouter(), keepPlan(2), keepState(route.PlanningReady), moved)
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if d.PlanKept == nil || d.PlanKept.Revision != 2 {
		t.Errorf("kept %+v, want revision 2", d.PlanKept)
	}
	_, fd = decideCmd(t, planRouter(), keepPlan(2), keepState(route.PlanningReady), ran)
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonNotWaitingOnPlan)
}
