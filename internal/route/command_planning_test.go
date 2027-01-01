package route_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// planningRouter is the default router with the sillage project's ask
// lane on.
func planningRouter() route.Router {
	return askRouter(&profile.AskSession{Name: "ask-sillage", Variant: "claude-sonnet", TurnTimeoutSeconds: 120})
}

// planningState is task 5's fresh state with its planning in state
// ("" for a task never planned).
func planningState(state string) route.State {
	task := openTask(nil, "claude-opus")
	task.Title = "Italian"
	p := &route.PlanningState{State: state}
	if state != "" {
		p.Request = "earlier"
	}
	return route.State{Task: task, AgentSubtasks: &route.AgentSubtasks{}, Planning: p}
}

var (
	planNow        = event.Command{Name: event.CommandPlanNow}
	cancelPlanning = event.Command{Name: event.CommandCancelPlanning}
	// backToBacklog is the status change out of waiting on the owner.
	backToBacklog = &route.StatusChange{TaskID: 5, Status: route.StatusBacklog, From: []string{route.StatusWaitingOnYou}}
)

// askSpecOf is the spec of an ask-session action's detail.
func askSpecOf(t *testing.T, detail string) route.AskSpec {
	t.Helper()
	var spec route.AskSpec
	if err := json.Unmarshal([]byte(detail), &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

// TestPlanNowAsksTheSession: a plan-now on a task in the backlog, never
// planned or whose last request ended, asks the project's Session with
// the planning request (the command's key) and the owner's text, and
// records the new request; the task stays in the backlog.
func TestPlanNowAsksTheSession(t *testing.T) {
	for _, state := range []string{"", route.PlanningSuperseded, route.PlanningFailed} {
		t.Run("state "+state, func(t *testing.T) {
			c := planNow
			c.Text = "Keep the CLI in English."
			d, fd := decideCmd(t, planningRouter(), c, planningState(state), rowStatus(route.StatusBacklog))
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []string{"ask-session:kelos-session/kelos-agents/ask-sillage:5/" + cmdKey}
			if got := keys(fd.Actions); !reflect.DeepEqual(got, want) {
				t.Fatalf("actions %v, want %v", got, want)
			}
			wantSpec := route.AskSpec{Task: 5, Project: "sillage", Title: "Italian", Text: c.Text,
				Variant: "claude-sonnet", TurnTimeoutSeconds: 120, PlanRequest: cmdKey}
			if spec := askSpecOf(t, fd.Actions[0].Detail); spec != wantSpec {
				t.Errorf("spec %+v, want %+v", spec, wantSpec)
			}
			wantPlanning := &route.PlanningChange{Task: 5, Request: cmdKey, Text: "Keep the CLI in English."}
			if !reflect.DeepEqual(d.Planning, wantPlanning) {
				t.Errorf("planning %+v, want %+v", d.Planning, wantPlanning)
			}
			if d.StatusChange != nil {
				t.Errorf("status %+v, want none", d.StatusChange)
			}
		})
	}
}

// TestPlanNowAnswersTheSession: a plan-now on a task its answered
// request put in waiting on the owner (the owner's answer, or a request
// for changes) asks again and takes the task back to the backlog.
func TestPlanNowAnswersTheSession(t *testing.T) {
	for _, state := range route.PlanningAnswered {
		t.Run(state, func(t *testing.T) {
			d, fd := decideCmd(t, planningRouter(), planNow, planningState(state), rowStatus(route.StatusWaitingOnYou))
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			if !reflect.DeepEqual(d.StatusChange, backToBacklog) {
				t.Errorf("status %+v, want %+v", d.StatusChange, backToBacklog)
			}
			if d.Planning == nil || d.Planning.Request != cmdKey {
				t.Errorf("planning %+v, want the new request", d.Planning)
			}
		})
	}
}

// TestPlanNowRefusals: a closed task, one that is not a do task, a
// project without an ask lane, a task whose work started (or waits to,
// or ran once), one waiting on the owner for anything but its planning,
// a request still under way and an approved plan are refused, nothing
// queued; an unread planning is retried.
func TestPlanNowRefusals(t *testing.T) {
	done := planningState("")
	done.Task.Done = true
	askMode := planningState("")
	askMode.Task.Mode = event.NewTaskAsk
	approved := planningState(route.PlanningReady)
	approved.Planning.PlanApproved = true
	unread := planningState("")
	unread.Planning = nil
	backlog := rowStatus(route.StatusBacklog)
	for name, c := range map[string]struct {
		r       route.Router
		st      route.State
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		"done":               {planningRouter(), done, backlog, route.Ignore, route.ReasonTaskDone},
		"ask mode":           {planningRouter(), askMode, backlog, route.Ignore, route.ReasonNotDoTask},
		"no ask lane":        {router(), planningState(""), backlog, route.Ignore, route.ReasonAskOff},
		"unread":             {planningRouter(), unread, backlog, route.Retry, route.ReasonStateUnavailable},
		"queued":             {planningRouter(), planningState(""), rowStatus(route.StatusQueued), route.Ignore, route.ReasonInProgress},
		"running":            {planningRouter(), planningState(""), rowStatus(route.StatusRunning, liveRun), route.Ignore, route.ReasonInProgress},
		"ran once":           {planningRouter(), planningState(""), rowStatus(route.StatusBacklog, finishedRun()), route.Ignore, route.ReasonInProgress},
		"waiting, unplanned": {planningRouter(), planningState(route.PlanningFailed), rowStatus(route.StatusWaitingOnYou), route.Ignore, route.ReasonInProgress},
		"waiting":            {planningRouter(), planningState(route.PlanningWaiting), backlog, route.Ignore, route.ReasonPlanningPending},
		"planning":           {planningRouter(), planningState(route.PlanningActive), backlog, route.Ignore, route.ReasonPlanningPending},
		"plan approved":      {planningRouter(), approved, rowStatus(route.StatusWaitingOnYou), route.Ignore, route.ReasonPlanApproved},
	} {
		t.Run(name, func(t *testing.T) {
			d, fd := decideCmd(t, c.r, planNow, c.st, c.led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 || d.Planning != nil || d.StatusChange != nil {
				t.Errorf("actions %v, planning %+v, status %+v; want none", keys(fd.Actions), d.Planning, d.StatusChange)
			}
		})
	}
}

// finishedRun is a finished implementation run of task 5.
func finishedRun() route.RunRecord {
	r := liveRun
	r.Active = false
	return r
}

// TestCancelPlanning: a cancel-planning supersedes the open request as
// cancelled, only in the states it read (From), queuing nothing; an
// answered request's task goes back to the backlog, a pending one's
// stays.
func TestCancelPlanning(t *testing.T) {
	for _, c := range []struct {
		state, status string
		from          []string
		change        *route.StatusChange
	}{
		{route.PlanningWaiting, route.StatusBacklog, route.PlanningPending, nil},
		{route.PlanningActive, route.StatusBacklog, route.PlanningPending, nil},
		{route.PlanningNeedsAnswer, route.StatusWaitingOnYou, route.PlanningAnswered, backToBacklog},
		{route.PlanningReady, route.StatusWaitingOnYou, route.PlanningAnswered, backToBacklog},
	} {
		t.Run(c.state, func(t *testing.T) {
			d, fd := decideCmd(t, planningRouter(), cancelPlanning, planningState(c.state), rowStatus(c.status))
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := &route.PlanningChange{Task: 5, Reason: route.PlanningReasonCancelled, From: c.from}
			if len(fd.Actions) != 0 || !reflect.DeepEqual(d.Planning, want) {
				t.Errorf("actions %v, planning %+v; want none, %+v", keys(fd.Actions), d.Planning, want)
			}
			if !reflect.DeepEqual(d.StatusChange, c.change) {
				t.Errorf("status %+v, want %+v", d.StatusChange, c.change)
			}
		})
	}
}

// TestCancelPlanningRefusals: a closed task, and a task without an open
// request (never planned, superseded, or failed with the task since
// moved out of the backlog), are refused; an unread planning is retried.
func TestCancelPlanningRefusals(t *testing.T) {
	done := planningState(route.PlanningWaiting)
	done.Task.Done = true
	unread := planningState("")
	unread.Planning = nil
	for name, c := range map[string]struct {
		st      route.State
		outcome route.Outcome
		reason  string
	}{
		"done":       {done, route.Ignore, route.ReasonTaskDone},
		"unread":     {unread, route.Retry, route.ReasonStateUnavailable},
		"never":      {planningState(""), route.Ignore, route.ReasonNoPlanning},
		"superseded": {planningState(route.PlanningSuperseded), route.Ignore, route.ReasonNoPlanning},
		"failed":     {planningState(route.PlanningFailed), route.Ignore, route.ReasonNoPlanning},
	} {
		t.Run(name, func(t *testing.T) {
			status := route.StatusBacklog
			if name == "failed" {
				// A failed request is ended only while its task is in the
				// backlog (TestCancelPlanningOfAFailedRequest).
				status = route.StatusRunning
			}
			d, fd := decideCmd(t, planningRouter(), cancelPlanning, c.st, rowStatus(status))
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if d.Planning != nil || d.StatusChange != nil {
				t.Errorf("planning %+v, status %+v; want none", d.Planning, d.StatusChange)
			}
		})
	}
}

// TestCancelPlanningOfAFailedRequest: the failed request of a task in
// the backlog is ended as cancelled, only while still failed (From),
// its task left in the backlog: the failed panel's Keep for later.
func TestCancelPlanningOfAFailedRequest(t *testing.T) {
	d, fd := decideCmd(t, planningRouter(), cancelPlanning, planningState(route.PlanningFailed),
		rowStatus(route.StatusBacklog))
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	want := &route.PlanningChange{Task: 5, Reason: route.PlanningReasonCancelled, From: []string{route.PlanningFailed}}
	if len(fd.Actions) != 0 || !reflect.DeepEqual(d.Planning, want) || d.StatusChange != nil {
		t.Errorf("actions %v, planning %+v, status %+v; want none, %+v, none", keys(fd.Actions), d.Planning,
			d.StatusChange, want)
	}
}

// TestStartSupersedesPlanning: Dispatch while a request is open
// starts the task from its current idea and supersedes the request; a
// start with no open request writes no planning.
func TestStartSupersedesPlanning(t *testing.T) {
	start := event.Command{Name: event.CommandStart}
	for _, c := range []struct {
		state string
		want  *route.PlanningChange
	}{
		{route.PlanningWaiting, &route.PlanningChange{Task: 5, Reason: route.PlanningReasonStarted}},
		{route.PlanningActive, &route.PlanningChange{Task: 5, Reason: route.PlanningReasonStarted}},
		{route.PlanningFailed, nil}, {"", nil},
	} {
		t.Run("state "+c.state, func(t *testing.T) {
			d, fd := decideCmd(t, planningRouter(), start, planningState(c.state), rowStatus(route.StatusBacklog))
			expectFamily(t, fd, run.TaskCommand, route.Dispatch, "")
			if !reflect.DeepEqual(d.Planning, c.want) {
				t.Errorf("planning %+v, want %+v", d.Planning, c.want)
			}
		})
	}
}

// TestStartFromAnAnsweredPlanning: a start of a task its answered
// request holds in waiting on the owner, never run, starts it and
// supersedes the request; a task that ran once, or waits on the owner
// for anything else, is still in progress.
func TestStartFromAnAnsweredPlanning(t *testing.T) {
	start := event.Command{Name: event.CommandStart}
	waiting := rowStatus(route.StatusWaitingOnYou)
	d, fd := decideCmd(t, planningRouter(), start, planningState(route.PlanningNeedsAnswer), waiting)
	expectFamily(t, fd, run.TaskCommand, route.Dispatch, "")
	if want := (&route.PlanningChange{Task: 5, Reason: route.PlanningReasonStarted}); !reflect.DeepEqual(d.Planning, want) {
		t.Errorf("planning %+v, want %+v", d.Planning, want)
	}
	for name, c := range map[string]struct {
		st  route.State
		led replay.Ledger
	}{
		"ran once":    {planningState(route.PlanningReady), rowStatus(route.StatusWaitingOnYou, finishedRun())},
		"not planned": {planningState(""), waiting},
		"failed":      {planningState(route.PlanningFailed), waiting},
	} {
		t.Run(name, func(t *testing.T) {
			d, fd := decideCmd(t, planningRouter(), start, c.st, c.led)
			expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonInProgress)
			if d.Planning != nil {
				t.Errorf("planning %+v, want none", d.Planning)
			}
		})
	}
}

// TestStartOfAnApprovedPlanKeepsItsPlanning: Gordon's own start of an
// approved plan (route.PlanStartKey) leaves the planning as the approval
// left it.
func TestStartOfAnApprovedPlanKeepsItsPlanning(t *testing.T) {
	c := event.Command{Name: event.CommandStart, Key: route.PlanStartKey}
	d, fd := decideCmd(t, planningRouter(), c, planningState(route.PlanningReady), rowStatus(route.StatusBacklog))
	expectFamily(t, fd, run.TaskCommand, route.Dispatch, "")
	if d.Planning != nil {
		t.Errorf("planning %+v, want none", d.Planning)
	}
}

// TestCloseSupersedesPlanning: a close as won't do, a close as done and
// a delete supersede the open request as closed; a refused close writes
// no planning.
func TestCloseSupersedesPlanning(t *testing.T) {
	want := &route.PlanningChange{Task: 5, Reason: route.PlanningReasonClosed}
	for _, name := range []event.CommandName{event.CommandClose, event.CommandComplete, event.CommandDelete} {
		t.Run(string(name), func(t *testing.T) {
			for _, state := range route.PlanningOpen {
				d, fd := decideCmd(t, planningRouter(), event.Command{Name: name}, planningState(state),
					rowStatus(route.StatusBacklog))
				expectFamily(t, fd, run.TaskCommand, route.Act, "")
				if !reflect.DeepEqual(d.Planning, want) {
					t.Errorf("%s: planning %+v, want %+v", state, d.Planning, want)
				}
			}
			if name == event.CommandDelete {
				return // a closed task is deleted too: a delete is never refused as task-done
			}
			done := planningState(route.PlanningWaiting)
			done.Task.Done = true
			d, fd := decideCmd(t, planningRouter(), event.Command{Name: name}, done, rowStatus(route.StatusDone))
			expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonTaskDone)
			if d.Planning != nil {
				t.Errorf("closed task: planning %+v, want none", d.Planning)
			}
		})
	}
}

// TestApprovePlanSupersedesAPendingRequest: approving a revision while a
// newer request is still pending supersedes it as approved (only while
// pending, From); an answered request's plan is the one approved, left.
func TestApprovePlanSupersedesAPendingRequest(t *testing.T) {
	for _, c := range []struct {
		state string
		want  *route.PlanningChange
	}{
		{route.PlanningActive, &route.PlanningChange{Task: 5, Reason: route.PlanningReasonApproved,
			From: route.PlanningPending}},
		{route.PlanningReady, nil},
	} {
		t.Run(c.state, func(t *testing.T) {
			st := planState(oneTaskPlan(route.PlanChoices{}))
			st.Planning = &route.PlanningState{Request: "r", State: c.state}
			d, fd := decideCmd(t, planRouter(), approvePlan(2), st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			if !reflect.DeepEqual(d.Planning, c.want) {
				t.Errorf("planning %+v, want %+v", d.Planning, c.want)
			}
		})
	}
}

// TestPlanningCommandsReadThePlanning: the planning commands and the
// commands that end an open request read the task's planning; an ask
// does not.
func TestPlanningCommandsReadThePlanning(t *testing.T) {
	for name, want := range map[event.CommandName]bool{event.CommandPlanNow: true, event.CommandCancelPlanning: true,
		event.CommandStart: true, event.CommandClose: true, event.CommandComplete: true, event.CommandDelete: true,
		event.CommandApprovePlan: true, event.CommandKeepPlan: true, event.CommandAsk: false} {
		c := event.Command{Name: name}
		switch name {
		case event.CommandAsk:
			c.Text = "why?"
		case event.CommandApprovePlan, event.CommandKeepPlan:
			c.Revision = 1
		}
		ev, err := event.Parse(cmd(t, c))
		if err != nil {
			t.Fatal(err)
		}
		if got := router().Reads(ev).Planning; got != want {
			t.Errorf("%s reads planning %v, want %v", name, got, want)
		}
	}
}
