package route

import (
	"slices"
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// planStartedStatuses are the statuses of a task whose work started
// already (or waits to start): a plan is approved only before. A task
// waiting on the owner is plannable while no run of it was ever
// recorded: its ask answered with the plan.
var planStartedStatuses = []string{StatusQueued, StatusRunning, StatusReview, StatusReadyToMerge}

// runPlanCommand decides a plan command on t; it reports false for any
// other command.
func (r Router) runPlanCommand(res *commanded, c event.Command, proj profile.Project, t event.Task, st State, led Ledger) bool {
	switch c.Name {
	case event.CommandApprovePlan:
		r.cmdApprovePlan(res, proj, c, t, st, led)
	case event.CommandKeepPlan:
		cmdKeepPlan(res, c, t, st, led)
	default:
		return false
	}
	return true
}

// planRevision is the revision a plan command names, once it may be
// decided: refused on a done task (an archived one before, runCommand)
// and on a task that is not a do task, without a plan (ReasonNoPlan) or
// naming a revision the task never had (ReasonUnknownPlanRevision); a
// revision a newer one replaced is stale (ReasonPlanChanged) and the
// approved one approved already (ReasonPlanApproved, a duplicate an
// approve-plan's caller turns its outcome into). nil once fd holds why.
func planRevision(fd *FamilyDecision, c event.Command, t event.Task, st State) *PlanRevision {
	p := st.Plan
	switch {
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case t.Mode != "" && t.Mode != event.NewTaskDo:
		refuse(fd, ReasonNotDoTask)
	case p == nil:
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
	case p.Latest == 0:
		refuse(fd, ReasonNoPlan)
	case c.Revision > p.Latest:
		fd.Outcome, fd.Reason = Reject, ReasonUnknownPlanRevision
	case c.Revision == p.Approved:
		fd.Outcome, fd.Reason = Duplicate, ReasonPlanApproved
	case c.Revision < p.Latest:
		fd.Outcome, fd.Reason = Stale, ReasonPlanChanged
	case p.Revision == nil || p.Revision.Revision != c.Revision:
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
	default:
		return p.Revision
	}
	return nil
}

// cmdKeepPlan keeps the named revision, the latest, as an unapproved
// draft for later: the keep recorded (Decision.PlanKept), the answered
// planning request that put the task in waiting on the owner superseded
// (PlanningReasonKept), and the task back in the backlog. The revision
// stays approvable. Refused as planRevision says, the approved revision
// being no draft to keep (ReasonPlanApproved, refused), and on a task
// its planning does not hold waiting on the owner
// (ReasonNotWaitingOnPlan); the revision kept already, its task still
// in the backlog, is a duplicate (ReasonPlanKept).
func cmdKeepPlan(res *commanded, c event.Command, t event.Task, st State, led Ledger) {
	fd := &res.fd
	switch {
	case planRevision(fd, c, t, st) == nil:
		if fd.Reason == ReasonPlanApproved {
			refuse(fd, ReasonPlanApproved)
		}
	case st.Planning == nil:
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
	case st.Plan.Kept == c.Revision && led.TaskStatus(t.ID) == StatusBacklog:
		fd.Outcome, fd.Reason = Duplicate, ReasonPlanKept
	case !planningHeldStart(t, st, led):
		refuse(fd, ReasonNotWaitingOnPlan)
	default:
		fd.Outcome = Act
		res.kept = &PlanKeep{Task: t.ID, Revision: c.Revision}
		res.planning = &PlanningChange{Task: t.ID, Reason: PlanningReasonKept, From: PlanningAnswered}
		res.status = change(t.ID, StatusBacklog, StatusWaitingOnYou)
	}
}

// cmdApprovePlan approves the named revision, the latest, of t's plan
// (refused as planRevision says, and while t's work started or waits
// to: ReasonInProgress): its execution choices resolved against the
// trusted configuration and the defaults now (a choice no longer
// configured is refused, never replaced), the approval recorded with
// them (Decision.Plan), the task back in the backlog from waiting on the
// owner, and its apply-plan action adopting the revision's title and
// brief. A one-task plan's action also writes the resolved choices to
// the task's row and then queues Gordon's own start of it; a children
// plan creates each child as an approved subtask of t (the
// create-subtasks path), which the agent subtask scheduler starts as
// their blockers allow: t gets no run of its own. The command's
// PlanChoices replace a one-task revision's choices, checked as its
// own are; a children plan refuses them (ReasonPlanChoicesChildren).
func (r Router) cmdApprovePlan(res *commanded, proj profile.Project, c event.Command, t event.Task, st State, led Ledger) {
	fd := &res.fd
	rev := planRevision(fd, c, t, st)
	switch p := r.Config.Policy; {
	case rev == nil:
		return
	case slices.Contains(planStartedStatuses, led.TaskStatus(t.ID)) || len(led.TaskRuns(t.ID, run.TaskFamilies)) > 0:
		refuse(fd, ReasonInProgress)
		return
	case p.NoAgentLabel != "" && t.HasLabel(p.NoAgentLabel):
		refuse(fd, ReasonNoAgentLabel)
		return
	case st.AgentSubtasks.Unapproved():
		refuse(fd, ReasonProposalNotApproved)
		return
	case st.Defaults == nil || st.TaskResources == nil:
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
		return
	}
	approval := &PlanApproval{Task: t.ID, Revision: rev.Revision}
	apply := PlanApply{Title: rev.Title, Description: rev.Brief}
	if rev.Shape == PlanShapeChildren {
		if c.PlanChoices.Any() {
			fd.Outcome, fd.Reason = Reject, ReasonPlanChoicesChildren
			return
		}
		res.subtasks = r.planChildren(fd, proj, t, *rev, st, &approval.Resolved)
		if res.subtasks == nil {
			return
		}
	} else {
		choices, reason := r.planTaskChoices(rev.Task, c.PlanChoices, t, st)
		if reason.reason != "" {
			fd.Outcome, fd.Reason = reason.outcome, reason.reason
			return
		}
		approval.Resolved.Task, apply.Choices, apply.Start = &choices, &choices, true
	}
	res.plan = approval
	fd.Actions = append([]action.Action{applyPlanAction(t.ID, rev.Revision, apply)}, fd.Actions...)
	fd.Outcome = Act
}

// applyPlanAction is the apply-plan action of revision of task: one per
// approved revision.
func applyPlanAction(task int64, revision int, apply PlanApply) action.Action {
	a := action.New(action.ApplyPlan, action.Task(task), strconv.Itoa(revision))
	a.Detail = string(mustJSON(apply))
	return a
}

// planChildren are the subtask writes of a children plan's approval:
// each child an approved proposal of t, created through the
// create-task path in t's project (each after the one before it, so its
// blockers among its siblings exist), its choices resolved into
// resolved.Children. Refused whole, with no action, on a task that is
// itself an agent's subtask (ReasonSubtaskDepth) or on a choice the
// configuration refuses. nil once fd holds why.
func (r Router) planChildren(fd *FamilyDecision, proj profile.Project, t event.Task, rev PlanRevision, st State,
	resolved *PlanResolved) *SubtaskWrites {
	have := storedSubtasks(fd, st)
	switch {
	case have == nil:
		return nil
	case have.Nested:
		fd.Outcome, fd.Reason = Reject, ReasonSubtaskDepth
		return nil
	}
	batch := PlanBatch(t.ID)
	w := &SubtaskWrites{Parent: t.ID, Batch: batch}
	for i, child := range rev.Children {
		choices, reason := r.planChildChoices(child.PlanChoices, proj, st)
		if reason.reason != "" {
			fd.Outcome, fd.Reason, fd.Actions = reason.outcome, reason.reason, nil
			return nil
		}
		resolved.Children = append(resolved.Children, choices)
		p, a, refused := r.planChild(proj, t, batch, i, child, choices, *st.Defaults)
		if refused != "" {
			fd.Outcome, fd.Reason, fd.Actions = Reject, refused, nil
			return nil
		}
		if i > 0 {
			a = a.WaitFor(fd.Actions[len(fd.Actions)-1])
		}
		fd.Actions = append(fd.Actions, a)
		w.Proposals = append(w.Proposals, p)
	}
	return w
}

// planChild is the approved proposal and the create-task action of the
// child at position of batch, with its resolved choices: a do subtask
// of t, as create-subtasks makes one. reason is NewTask's refusal, ""
// when it can be created.
func (r Router) planChild(proj profile.Project, t event.Task, batch string, position int, child PlanChild,
	choices PlanChoices, d ProjectDefaults) (NewProposal, action.Action, string) {
	key := SubtaskKey(batch, position)
	n := event.CommandNewTask{Title: child.Title, Description: child.Brief, Agent: choices.Agent, Mode: event.SubtaskDo,
		Effort: choices.Effort, Cores: choices.Cores, Memory: choices.Memory,
		Relations: []event.CommandRelation{{Kind: event.RelationParent, Other: t.ID}}}
	spec, reason := r.NewTask(proj, d, n)
	if reason != "" {
		return NewProposal{}, action.Action{}, reason
	}
	p := NewProposal{Key: key, Position: position, Title: child.Title, Mode: event.SubtaskDo, State: ProposalApproved,
		Cores: choices.Cores, Memory: choices.Memory}
	for _, b := range child.BlockedBy {
		p.BlockedBy = append(p.BlockedBy, SubtaskKey(batch, b))
	}
	spec.Proposal, spec.SiblingBlockers = true, p.BlockedBy
	return p, createTask(proj.ID, key, spec), ""
}
