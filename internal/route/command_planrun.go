package route

import (
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// ReasonPlanRunStale ignores a plan-run whose request is no longer the
// task's pending one handed to a run: superseded, failed or replaced
// since the ask lane handed it off.
const ReasonPlanRunStale = "plan-run-stale"

// planStopKeySuffix ends the key of the cancel that stops a superseded
// request's plan run, apart from a cancel of the task's agent runs in
// the same decision (a close's, a delete's).
const planStopKeySuffix = ":plan"

// cmdPlanRun decides Gordon's own hand-off of t's planning request to a
// plan run (run.TaskPlan, read-only in the plan mode, named after the
// request so a redelivered hand-off submits none), the ask lane having
// found the project Session busy. The run takes the task's agent (its
// project's default without one) and effort; it is no work on the task,
// so the task's status stays as it is. Its request becomes planning
// under the run (Decision.Planning); a run the router refuses (its
// profile, its name) fails the request at once, as one the dispatch
// builder refuses does (dispatch.Prepare), so the owner may plan again.
// A request no longer pending and handed off is ignored.
func (r Router) cmdPlanRun(res *commanded, proj profile.Project, c event.Command, t event.Task, st State, led Ledger) {
	fd, p := &res.fd, st.Planning
	switch {
	case p == nil:
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
		return
	case t.Done:
		refuse(fd, ReasonTaskDone)
		return
	case p.Request != c.PlanRequest || !p.In(PlanningPending) || !p.Handed:
		refuse(fd, ReasonPlanRunStale)
		return
	}
	*fd = r.family(run.TaskPlan, proj.Name)
	variant := r.taskAgent(t, st)
	id := taskLed(t, run.Identity{Family: run.TaskPlan, Project: proj.Name, Variant: variant, TaskID: t.ID,
		PlanRequest: c.PlanRequest})
	rn, _, ok := r.submit(fd, led, id, profile.Request{Project: proj.Name, Variant: variant, Mode: profile.ModePlan,
		Effort: t.Effort})
	switch {
	case ok:
		res.planning = &PlanningChange{Task: t.ID, Request: c.PlanRequest, Run: rn.Name}
	case fd.Outcome != Duplicate:
		res.planning = PlanRunRefused(t.ID, c.PlanRequest)
	}
}

// PlanRunRefused is the planning write of a plan run that could not be
// dispatched: its request fails (PlanningReasonRunRefused).
func PlanRunRefused(task int64, request string) *PlanningChange {
	return &PlanningChange{Task: task, Request: request, Failed: true, Reason: PlanningReasonRunRefused}
}

// planRunStop is the family stopping t's live plan runs once c's planning
// write supersedes its request (a cancel-planning, a start, a close, a
// complete, a delete, an approval): a plan run of an ended request is
// cancelled, and its late end archived as superseded. nil for any other
// write, or with no live plan run.
func (r Router) planRunStop(proj profile.Project, t event.Task, c *PlanningChange, led Ledger) *FamilyDecision {
	if c == nil || c.Request != "" || c.Run != "" || c.Failed {
		return nil
	}
	var live []string
	for _, rec := range led.TaskRuns(t.ID, []run.Family{run.TaskPlan}) {
		if rec.Active {
			live = append(live, rec.Name)
		}
	}
	if len(live) == 0 {
		return nil
	}
	fd := r.family(run.TaskPlan, proj.Name)
	fd.Outcome = Act
	cancel := r.cancelRuns(&fd, t, live)
	fd.Actions[len(fd.Actions)-1].Key = cancel.Key + planStopKeySuffix
	return &fd
}
