package route

import (
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
)

// planningReads are the commands that read their task's planning
// (Reads.Planning): the planning commands, those that end its open
// request (a start, a close, a complete, a delete, a plan's approval or
// its keep), Gordon's hand-off of a request to a plan run, and a move,
// which a planning Session's links to its request (planningMove).
var planningReads = []event.CommandName{event.CommandPlanNow, event.CommandCancelPlanning, event.CommandStart,
	event.CommandClose, event.CommandComplete, event.CommandDelete, event.CommandApprovePlan, event.CommandKeepPlan,
	event.CommandPlanRun, event.CommandMove}

// supersedeReasons are the reasons each command that ends an open
// planning request records.
var supersedeReasons = map[event.CommandName]string{event.CommandStart: PlanningReasonStarted,
	event.CommandClose: PlanningReasonClosed, event.CommandComplete: PlanningReasonClosed,
	event.CommandDelete: PlanningReasonClosed, event.CommandApprovePlan: PlanningReasonApproved}

// runPlanningCommand decides a planning command on t; it reports false
// for any other command.
func (r Router) runPlanningCommand(res *commanded, c event.Command, proj profile.Project, t event.Task, st State,
	led Ledger) bool {
	switch c.Name {
	case event.CommandPlanNow:
		r.cmdPlanNow(res, proj, c, t, st, led)
	case event.CommandCancelPlanning:
		cmdCancelPlanning(res, t, st, led)
	case event.CommandPlanRun:
		r.cmdPlanRun(res, proj, c, t, st, led)
	default:
		return false
	}
	return true
}

// cmdPlanNow asks t's project planning Session (AskAgents) for t's
// plan: an ask-session
// action whose spec carries the request (AskSpec.PlanRequest, the
// command's key), and the new request, waiting, with the owner's text
// (Decision.Planning), which a re-plan of the task moved by its Session
// asks again (event.ReplanCommand).
// Refused on a closed task, one that is not a do task, without an ask
// session, while its work started or waits to (ReasonInProgress: a task
// waiting on the owner is plannable only when its planning put it
// there, or when its only runs are moved runs, workRuns), while a
// request is still under way (ReasonPlanningPending), and once its plan
// is approved (ReasonPlanApproved). A task waiting on the owner (its
// answered request's, or its move run's) goes back to the backlog.
func (r Router) cmdPlanNow(res *commanded, proj profile.Project, c event.Command, t event.Task, st State, led Ledger) {
	fd, p := &res.fd, st.Planning
	switch status := led.TaskStatus(t.ID); {
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case t.Mode != "" && t.Mode != event.NewTaskDo:
		refuse(fd, ReasonNotDoTask)
	case proj.AskSession == nil:
		refuse(fd, ReasonAskOff)
	case p == nil:
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
	case slices.Contains(planStartedStatuses, status) || len(workRuns(t.ID, proj.Name, led)) > 0,
		status == StatusWaitingOnYou && !p.In(PlanningAnswered) && !onlyMovedRuns(t.ID, proj.Name, led):
		refuse(fd, ReasonInProgress)
	case p.In(PlanningPending):
		refuse(fd, ReasonPlanningPending)
	case p.PlanApproved:
		refuse(fd, ReasonPlanApproved)
	default:
		fd.Outcome = Act
		fd.Actions = append(fd.Actions, askAction(proj, c, t, *proj.AskSessionFor(st.AskAgents.plan()...)))
		res.planning = &PlanningChange{Task: t.ID, Request: c.Key, Text: c.Text}
		if status == StatusWaitingOnYou {
			res.status = change(t.ID, StatusBacklog, StatusWaitingOnYou)
		}
	}
}

// cmdCancelPlanning supersedes t's open planning request
// (PlanningOpen): its late reply is archived as superseded, and a task
// its answered request put in waiting on the owner goes back to the
// backlog. The supersede ends the request only in the states the
// decision read (pending, answered or failed: From), so a reply that
// answered it meanwhile is not superseded with its task left waiting on
// the owner. A failed request, its task still in the backlog, is ended
// the same way: the owner keeps the task for later rather than retry
// it. Refused on a closed task (its close superseded it) and without an
// open request, or a failed one of a task no longer in the backlog
// (ReasonNoPlanning).
func cmdCancelPlanning(res *commanded, t event.Task, st State, led Ledger) {
	fd, p := &res.fd, st.Planning
	switch {
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case p == nil:
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
	case p.State == PlanningFailed && led.TaskStatus(t.ID) == StatusBacklog:
		fd.Outcome = Act
		res.planning = &PlanningChange{Task: t.ID, Reason: PlanningReasonCancelled, From: []string{PlanningFailed}}
	case !p.In(PlanningOpen):
		refuse(fd, ReasonNoPlanning)
	case p.In(PlanningAnswered):
		fd.Outcome = Act
		res.planning = &PlanningChange{Task: t.ID, Reason: PlanningReasonCancelled, From: PlanningAnswered}
		res.status = change(t.ID, StatusBacklog, StatusWaitingOnYou)
	default:
		fd.Outcome = Act
		res.planning = &PlanningChange{Task: t.ID, Reason: PlanningReasonCancelled, From: PlanningPending}
	}
}

// planningSuperseded is the planning change of command c that acted on
// t: a start, a close, a complete or a delete supersedes t's open
// request, and a plan's approval its pending one (an answered request's
// plan is the one approved); the approval of the revision kept for
// later relabels its kept request approved (FromReason), so the board's
// kept mark ends with it, a children plan's task staying in the backlog.
// Gordon's own start of an approved plan
// (PlanStartKey) leaves it: its approval did. nil for any other command,
// a refused one, or a task with no open request.
func planningSuperseded(c event.Command, t event.Task, st State, res commanded) *PlanningChange {
	reason, ok := supersedeReasons[c.Name]
	switch {
	case c.Name == event.CommandApprovePlan && (res.fd.Outcome == Act || res.fd.Outcome == Dispatch) &&
		st.Plan != nil && st.Plan.Kept != 0 && st.Plan.Kept == c.Revision && st.Planning.In([]string{PlanningSuperseded}):
		return &PlanningChange{Task: t.ID, Reason: reason, From: []string{PlanningSuperseded},
			FromReason: PlanningReasonKept}
	case !ok || c.Key == PlanStartKey || !st.Planning.In(PlanningOpen):
		return nil
	case res.fd.Outcome != Act && res.fd.Outcome != Dispatch:
		return nil
	case c.Name == event.CommandApprovePlan:
		if !st.Planning.In(PlanningPending) {
			return nil
		}
		return &PlanningChange{Task: t.ID, Reason: reason, From: PlanningPending}
	}
	return &PlanningChange{Task: t.ID, Reason: reason}
}

// planningHeldStart reports a start of t while its answered planning
// request (PlanningAnswered) holds it in waiting on the owner and no run
// of its work in project, its current one, was ever recorded (workRuns):
// the owner's Dispatch, which supersedes the request, rather than a
// start of work already under way.
func planningHeldStart(t event.Task, project string, st State, led Ledger) bool {
	return led.TaskStatus(t.ID) == StatusWaitingOnYou && st.Planning.In(PlanningAnswered) &&
		len(workRuns(t.ID, project, led)) == 0
}
