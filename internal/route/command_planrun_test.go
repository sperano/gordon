package route_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const (
	// planReq is the planning request the plan-runs hand off.
	planReq = "web-plan-1"
	// planRunName is task 5's plan run of planReq: grdn-5-sillage-plan-
	// and the first 8 hex digits of planReq's SHA-256.
	planRunName = "grdn-5-sillage-plan-76efd5bc"
	// planProfile is the sillage project's read-only plan profile.
	planProfile = "plan-readonly"
)

// planRunRouter is planningRouter with the sillage project's plan runs
// on: a read-only plan profile.
func planRunRouter() route.Router {
	r := planningRouter()
	r.Config.Profiles[planProfile] = profile.Profile{ReadOnly: true,
		Capabilities: []profile.Capability{"github-readonly"}}
	for i := range r.Config.Projects {
		if r.Config.Projects[i].Name == "sillage" {
			r.Config.Projects[i].Profiles[profile.ModePlan] = planProfile
		}
	}
	return r
}

// handedState is task 5's state with planReq in state, handed to a plan
// run, and assignees as the task's.
func handedState(state string, assignees ...string) route.State {
	st := planningState(state)
	st.Task = openTask(nil, assignees...)
	st.Planning.Request, st.Planning.Handed = planReq, true
	return st
}

// planRun is Gordon's own plan-run of planReq on task 5.
func planRun(t *testing.T, r route.Router, st route.State, led replay.Ledger) route.Decision {
	t.Helper()
	return r.DecideAuthenticated(gordonCmd(t, event.PlanRunCommand(5, planReq, "Keep it short.")), st, led)
}

// activePlanRun is task 5's live plan run of planReq.
var activePlanRun = route.RunRecord{Name: planRunName, Active: true, Exists: true, Family: run.TaskPlan, TaskID: 5}

// TestPlanRunDispatchesAPlanRun: a hand-off of the pending request
// dispatches one read-only plan run of the task's agent (its project's
// default without one, else the configuration's default variant) and
// effort, named after the request, and puts the request under that run;
// the task's status stays as it is.
func TestPlanRunDispatchesAPlanRun(t *testing.T) {
	noAgent := handedState(route.PlanningWaiting)
	withDefault := handedState(route.PlanningWaiting)
	withDefault.DefaultAgent = "claude-fable"
	for name, c := range map[string]struct {
		st      route.State
		variant string
	}{
		"the task's agent":      {handedState(route.PlanningWaiting, "claude-sonnet"), "claude-sonnet"},
		"the project's default": {withDefault, "claude-fable"},
		"the default variant":   {noAgent, "claude-opus"},
		"an active request":     {handedState(route.PlanningActive, "claude-sonnet"), "claude-sonnet"},
	} {
		t.Run(name, func(t *testing.T) {
			c.st.Task.Effort = "high"
			d := planRun(t, planRunRouter(), c.st, rowStatus(route.StatusBacklog))
			fd := family(t, d)
			expectFamily(t, fd, run.TaskPlan, route.Dispatch, "")
			if want := []string{"submit-task:kelos/kelos-agents/" + planRunName}; !reflect.DeepEqual(keys(fd.Actions), want) {
				t.Errorf("actions %v, want %v", keys(fd.Actions), want)
			}
			checkPlanRunRun(t, fd, c.variant)
			want := &route.PlanningChange{Task: 5, Request: planReq, Run: planRunName}
			if !reflect.DeepEqual(d.Planning, want) || d.StatusChange != nil {
				t.Errorf("planning %+v, status %+v; want %+v and none", d.Planning, d.StatusChange, want)
			}
		})
	}
}

// checkPlanRunRun checks fd's one run is task 5's plan run of planReq
// under variant, in the read-only plan profile, with effort high.
func checkPlanRunRun(t *testing.T, fd route.FamilyDecision, variant string) {
	t.Helper()
	if len(fd.Runs) != 1 {
		t.Fatalf("runs %+v, want one", fd.Runs)
	}
	rn := fd.Runs[0]
	wantID := run.Identity{Family: run.TaskPlan, Project: "sillage", Variant: variant, TaskID: 5, GordonTaskID: 5,
		PlanRequest: planReq}
	if rn.Name != planRunName || rn.Branch != "" || !reflect.DeepEqual(rn.Identity, wantID) {
		t.Errorf("run %q branch %q identity %+v, want %q, none, %+v", rn.Name, rn.Branch, rn.Identity, planRunName, wantID)
	}
	p := rn.Profile
	if p.Mode != profile.ModePlan || p.Profile != planProfile || !p.ReadOnly || p.Workspace != "sillage-readonly" ||
		p.Variant != variant || p.Effort != "high" {
		t.Errorf("profile %s %s read-only %v workspace %s variant %s effort %s, want plan %s true sillage-readonly %s high",
			p.Mode, p.Profile, p.ReadOnly, p.Workspace, p.Variant, p.Effort, planProfile, variant)
	}
}

// TestPlanRunIgnoresAStaleHandOff: a hand-off of a request that is no
// longer the task's, not handed off, or no longer pending is ignored, as
// one on a closed task; an unread planning is retried. None writes the
// planning.
func TestPlanRunIgnoresAStaleHandOff(t *testing.T) {
	other := handedState(route.PlanningWaiting, "claude-opus")
	other.Planning.Request = "web-plan-2"
	notHanded := handedState(route.PlanningWaiting, "claude-opus")
	notHanded.Planning.Handed = false
	done := handedState(route.PlanningWaiting, "claude-opus")
	done.Task.Done = true
	unread := handedState(route.PlanningWaiting, "claude-opus")
	unread.Planning = nil
	for name, c := range map[string]struct {
		st      route.State
		outcome route.Outcome
		reason  string
	}{
		"another request": {other, route.Ignore, route.ReasonPlanRunStale},
		"not handed off":  {notHanded, route.Ignore, route.ReasonPlanRunStale},
		"plan ready":      {handedState(route.PlanningReady, "claude-opus"), route.Ignore, route.ReasonPlanRunStale},
		"superseded":      {handedState(route.PlanningSuperseded, "claude-opus"), route.Ignore, route.ReasonPlanRunStale},
		"failed":          {handedState(route.PlanningFailed, "claude-opus"), route.Ignore, route.ReasonPlanRunStale},
		"done":            {done, route.Ignore, route.ReasonTaskDone},
		"unread":          {unread, route.Retry, route.ReasonStateUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			d := planRun(t, planRunRouter(), c.st, rowStatus(route.StatusBacklog))
			fd := family(t, d)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 || len(fd.Runs) != 0 || d.Planning != nil || d.StatusChange != nil {
				t.Errorf("actions %v, runs %+v, planning %+v, status %+v; want none", keys(fd.Actions), fd.Runs,
					d.Planning, d.StatusChange)
			}
		})
	}
}

// TestPlanRunRefusedFailsItsRequest: a plan run the configuration
// refuses (no plan profile) is a reject naming the refusal, and fails
// its request at once.
func TestPlanRunRefusedFailsItsRequest(t *testing.T) {
	d := planRun(t, planningRouter(), handedState(route.PlanningWaiting, "claude-opus"), rowStatus(route.StatusBacklog))
	fd := family(t, d)
	expectFamily(t, fd, run.TaskPlan, route.Reject, profile.CodeNoProfileForMode)
	if profile.CodeNoProfileForMode != "no-profile-for-mode" {
		t.Errorf("code %q, want no-profile-for-mode", profile.CodeNoProfileForMode)
	}
	want := &route.PlanningChange{Task: 5, Request: planReq, Failed: true, Reason: route.PlanningReasonRunRefused}
	if len(fd.Actions) != 0 || len(fd.Runs) != 0 || !reflect.DeepEqual(d.Planning, want) {
		t.Errorf("actions %v, runs %+v, planning %+v; want none, %+v", keys(fd.Actions), fd.Runs, d.Planning, want)
	}
	if route.PlanningReasonRunRefused != "run-refused" {
		t.Errorf("reason %q, want run-refused", route.PlanningReasonRunRefused)
	}
}

// TestPlanRunDuplicate: a redelivered hand-off whose plan run the ledger
// has (active, or finished but still in Kelos) is a duplicate, writing
// no planning.
func TestPlanRunDuplicate(t *testing.T) {
	finished := activePlanRun
	finished.Active = false
	for name, c := range map[string]struct {
		rec    route.RunRecord
		reason string
	}{
		"active": {activePlanRun, route.ReasonRunActive},
		"exists": {finished, route.ReasonRunExists},
	} {
		t.Run(name, func(t *testing.T) {
			d := planRun(t, planRunRouter(), handedState(route.PlanningActive, "claude-opus"),
				rowStatus(route.StatusBacklog, c.rec))
			fd := family(t, d)
			expectFamily(t, fd, run.TaskPlan, route.Duplicate, c.reason)
			if len(fd.Actions) != 0 || len(fd.Runs) != 0 || d.Planning != nil {
				t.Errorf("actions %v, runs %+v, planning %+v; want none", keys(fd.Actions), fd.Runs, d.Planning)
			}
		})
	}
}

// TestPlanRunOnlyGordons: a plan-run on any row but Gordon's own is
// malformed, the web app's included.
func TestPlanRunOnlyGordons(t *testing.T) {
	c := event.PlanRunCommand(5, planReq, "")
	st := handedState(route.PlanningWaiting, "claude-opus")
	for name, delivery := range map[string]event.Delivery{"stored": cmd(t, c), "web app": webCmd(t, c)} {
		t.Run(name, func(t *testing.T) {
			d := planRunRouter().DecideAuthenticated(delivery, st, rowStatus(route.StatusBacklog))
			if d.Outcome != route.Reject || d.Reason != route.ReasonMalformed || len(d.Families) != 0 ||
				d.Planning != nil {
				t.Errorf("decision %s/%s %+v planning %+v, want a malformed reject", d.Outcome, d.Reason, d.Families,
					d.Planning)
			}
		})
	}
}

// TestPlanRunReadsItsPlanning: a plan-run reads the task's planning and
// its project's defaults (its agent without one of its own).
func TestPlanRunReadsItsPlanning(t *testing.T) {
	ev, err := event.Parse(gordonCmd(t, event.PlanRunCommand(5, planReq, "")))
	if err != nil {
		t.Fatal(err)
	}
	if reads := router().Reads(ev); !reads.Planning || !reads.ProjectDefaults {
		t.Errorf("reads planning %v, project defaults %v; want both", reads.Planning, reads.ProjectDefaults)
	}
}

// planStopCancel is the cancel stopping task 5's plan run planRunName.
func planStopCancel() action.Action {
	return action.Action{Key: "cancel-run:task/5:plan", Kind: action.CancelRun, Target: action.Task(5),
		Detail: planRunName}
}

// TestSupersedingAPlanRunsRequestStopsIt: a cancel-planning, a start
// and a close of a task whose handed request's plan run is live add a
// family cancelling that run alone, under its own key (the plan suffix).
func TestSupersedingAPlanRunsRequestStopsIt(t *testing.T) {
	for name, c := range map[string]struct {
		c       event.Command
		outcome route.Outcome
	}{
		"cancel-planning": {cancelPlanning, route.Act},
		"start":           {event.Command{Name: event.CommandStart}, route.Dispatch},
		"close":           {event.Command{Name: event.CommandClose}, route.Act},
	} {
		t.Run(name, func(t *testing.T) {
			d := planRunRouter().DecideAuthenticated(cmd(t, c.c), handedState(route.PlanningActive, "claude-opus"),
				rowStatus(route.StatusBacklog, activePlanRun))
			if len(d.Families) != 2 {
				t.Fatalf("families %+v, want the command's and the plan run's stop", d.Families)
			}
			expectFamily(t, d.Families[0], run.TaskCommand, c.outcome, "")
			stop := d.Families[1]
			expectFamily(t, stop, run.TaskPlan, route.Act, "")
			if stop.Project != "sillage" || len(stop.Runs) != 0 ||
				!reflect.DeepEqual(stop.Actions, []action.Action{planStopCancel()}) {
				t.Errorf("stop %+v, want only %+v", stop, planStopCancel())
			}
		})
	}
}

// TestCloseStopsItsAgentAndPlanRunsApart: a close cancelling the task's
// live implementation run and its live plan run does so under two keys.
func TestCloseStopsItsAgentAndPlanRunsApart(t *testing.T) {
	d := planRunRouter().DecideAuthenticated(cmd(t, event.Command{Name: event.CommandClose}),
		handedState(route.PlanningActive, "claude-opus"), rowStatus(route.StatusRunning, liveRun, activePlanRun))
	if len(d.Families) != 2 {
		t.Fatalf("families %+v, want the close's and the plan run's stop", d.Families)
	}
	var agentCancel []action.Action
	for _, a := range d.Families[0].Actions {
		if a.Kind == action.CancelRun {
			agentCancel = append(agentCancel, a)
		}
	}
	want := action.Action{Key: "cancel-run:task/5", Kind: action.CancelRun, Target: action.Task(5),
		Detail: liveRun.Name}
	if !reflect.DeepEqual(agentCancel, []action.Action{want}) {
		t.Errorf("close's cancels %+v, want %+v", agentCancel, want)
	}
	if got := d.Families[1].Actions; !reflect.DeepEqual(got, []action.Action{planStopCancel()}) {
		t.Errorf("stop's actions %+v, want %+v", got, planStopCancel())
	}
}

// TestNoPlanRunStop: no stop without a live plan run (finished, none, or
// another task's), nor for a planning write that supersedes nothing (a
// new request, a hand-off to a run, a refused command): the decision has
// the command's family alone.
func TestNoPlanRunStop(t *testing.T) {
	finished := activePlanRun
	finished.Active = false
	otherTask := activePlanRun
	otherTask.TaskID = 6
	olderRun := route.RunRecord{Name: "grdn-5-sillage-plan-240c4f57", Active: true, Exists: true, Family: run.TaskPlan,
		TaskID: 5}
	backlog := func(runs ...route.RunRecord) replay.Ledger { return rowStatus(route.StatusBacklog, runs...) }
	active := handedState(route.PlanningActive, "claude-opus")
	for name, c := range map[string]struct {
		delivery event.Delivery
		st       route.State
		led      replay.Ledger
		family   run.Family
		outcome  route.Outcome
		reason   string
	}{
		"finished plan run": {cmd(t, cancelPlanning), active, backlog(finished), run.TaskCommand, route.Act, ""},
		"no plan run":       {cmd(t, cancelPlanning), active, backlog(liveRun), run.TaskCommand, route.Act, ""},
		"another task's":    {cmd(t, cancelPlanning), active, backlog(otherTask), run.TaskCommand, route.Act, ""},
		"plan-now": {cmd(t, planNow), handedState(route.PlanningSuperseded, "claude-opus"), backlog(activePlanRun),
			run.TaskCommand, route.Act, ""},
		"refused cancel": {cmd(t, cancelPlanning), handedState(route.PlanningSuperseded, "claude-opus"),
			backlog(activePlanRun), run.TaskCommand, route.Ignore, route.ReasonNoPlanning},
		"hand-off": {gordonCmd(t, event.PlanRunCommand(5, planReq, "")), handedState(route.PlanningWaiting, "claude-opus"),
			backlog(olderRun), run.TaskPlan, route.Dispatch, ""},
	} {
		t.Run(name, func(t *testing.T) {
			d := planRunRouter().DecideAuthenticated(c.delivery, c.st, c.led)
			expectFamily(t, family(t, d), c.family, c.outcome, c.reason)
		})
	}
}
