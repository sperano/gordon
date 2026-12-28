package route_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

func keepPlan(revision int) event.Command {
	return event.Command{Name: event.CommandKeepPlan, Revision: revision}
}

// keepState is task 5 with revision 2 of a one-task plan as its latest,
// and its planning request in state.
func keepState(state string) route.State {
	st := planState(oneTaskPlan(route.PlanChoices{}))
	st.Planning = &route.PlanningState{Request: "earlier", State: state}
	return st
}

// TestKeepPlan: keeping the latest revision of a task its answered
// planning request holds in waiting on the owner records the keep under
// the command's delivery key, supersedes the request as kept (only while
// still answered) and returns the task to the backlog, queuing nothing.
func TestKeepPlan(t *testing.T) {
	for _, state := range route.PlanningAnswered {
		t.Run(state, func(t *testing.T) {
			d, fd := decideCmd(t, planRouter(), keepPlan(2), keepState(state), rowStatus(route.StatusWaitingOnYou))
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			wantKept := &route.PlanKeep{Task: 5, Revision: 2, By: planDelivery}
			wantPlanning := &route.PlanningChange{Task: 5, Reason: route.PlanningReasonKept, From: route.PlanningAnswered}
			if !reflect.DeepEqual(d.PlanKept, wantKept) {
				t.Errorf("kept %+v, want %+v", d.PlanKept, wantKept)
			}
			if !reflect.DeepEqual(d.Planning, wantPlanning) {
				t.Errorf("planning %+v, want %+v", d.Planning, wantPlanning)
			}
			if !reflect.DeepEqual(d.StatusChange, backToBacklog) {
				t.Errorf("status %+v, want %+v", d.StatusChange, backToBacklog)
			}
			if len(fd.Actions) != 0 || d.Plan != nil || d.Subtasks != nil {
				t.Errorf("actions %v, plan %+v, subtasks %+v: want none", keys(fd.Actions), d.Plan, d.Subtasks)
			}
		})
	}
}

// TestKeepPlanRefusals: a keep is refused as an approval's revision
// checks refuse it (a stale revision included), on the approved
// revision (no draft), and on a task its planning does not hold waiting
// on the owner: in the backlog, waiting on the owner for another reason,
// or with a run recorded. The revision kept already, its task in the
// backlog, is a duplicate; an unread planning is retried.
func TestKeepPlanRefusals(t *testing.T) {
	waiting := rowStatus(route.StatusWaitingOnYou)
	for _, c := range []struct {
		name    string
		rev     int
		st      func(*route.State)
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"archived", 2, nil, replay.Ledger{Archived: []int64{5}}, route.Ignore, route.ReasonTaskArchived},
		{"done", 2, func(st *route.State) { st.Task.Done = true }, waiting, route.Ignore, route.ReasonTaskDone},
		{"no plan", 2, func(st *route.State) { st.Plan = &route.PlanState{} }, waiting, route.Ignore,
			route.ReasonNoPlan},
		{"a revision never proposed", 3, nil, waiting, route.Reject, route.ReasonUnknownPlanRevision},
		{"a newer revision", 1, nil, waiting, route.Stale, route.ReasonPlanChanged},
		{"the approved revision", 2, func(st *route.State) { st.Plan.Approved = 2 }, waiting, route.Ignore,
			route.ReasonPlanApproved},
		{"planning unread", 2, func(st *route.State) { st.Planning = nil }, waiting, route.Retry,
			route.ReasonStateUnavailable},
		{"in the backlog", 2, nil, rowStatus(route.StatusBacklog), route.Ignore, route.ReasonNotWaitingOnPlan},
		{"waiting on the owner, planning superseded", 2, func(st *route.State) {
			st.Planning.State = route.PlanningSuperseded
		}, waiting, route.Ignore, route.ReasonNotWaitingOnPlan},
		{"waiting on the owner after a run", 2, nil, rowStatus(route.StatusWaitingOnYou, finishedRun()),
			route.Ignore, route.ReasonNotWaitingOnPlan},
		{"kept already, in the backlog", 2, func(st *route.State) { st.Plan.Kept = 2 },
			rowStatus(route.StatusBacklog), route.Duplicate, route.ReasonPlanKept},
		{"kept already, running since", 2, func(st *route.State) { st.Plan.Kept = 2 },
			rowStatus(route.StatusRunning), route.Ignore, route.ReasonNotWaitingOnPlan},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := keepState(route.PlanningReady)
			if c.st != nil {
				c.st(&st)
			}
			d, fd := decideCmd(t, planRouter(), keepPlan(c.rev), st, c.led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 || d.PlanKept != nil || d.Planning != nil || d.StatusChange != nil {
				t.Errorf("actions %v, kept %+v, planning %+v, status %+v: want none", keys(fd.Actions), d.PlanKept,
					d.Planning, d.StatusChange)
			}
		})
	}
}

// TestKeptPlanStaysApprovable: approving the kept revision from the
// backlog starts the work as any approval does and relabels its kept
// request approved (the board's kept mark ends with it, a children
// plan's task staying in the backlog); a superseded request with no
// revision kept is left as it is (only a pending request is superseded
// by an approval).
func TestKeptPlanStaysApprovable(t *testing.T) {
	relabel := &route.PlanningChange{Task: 5, Reason: route.PlanningReasonApproved,
		From: []string{route.PlanningSuperseded}, FromReason: route.PlanningReasonKept}
	for _, c := range []struct {
		name         string
		kept         int
		wantPlanning *route.PlanningChange
	}{
		{"kept", 2, relabel},
		{"never kept", 0, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := keepState(route.PlanningSuperseded)
			st.Plan.Kept = c.kept
			d, fd := decideCmd(t, planRouter(), approvePlan(2), st, rowStatus(route.StatusBacklog))
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			if d.Plan == nil || d.Plan.Revision != 2 || len(fd.Actions) != 1 || !applyOf(t, fd.Actions[0]).Start {
				t.Fatalf("plan %+v, actions %v: want revision 2 approved and started", d.Plan, keys(fd.Actions))
			}
			if !reflect.DeepEqual(d.Planning, c.wantPlanning) {
				t.Errorf("planning %+v, want %+v", d.Planning, c.wantPlanning)
			}
		})
	}
}

// TestRefusedApprovalOfAKeptPlan: a refused approval of the kept
// revision leaves its kept request as it is.
func TestRefusedApprovalOfAKeptPlan(t *testing.T) {
	st := keepState(route.PlanningSuperseded)
	st.Plan.Kept = 2
	d, fd := decideCmd(t, planRouter(), approvePlan(2), st, rowStatus(route.StatusQueued))
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonInProgress)
	if d.Planning != nil {
		t.Errorf("planning %+v, want none", d.Planning)
	}
}
