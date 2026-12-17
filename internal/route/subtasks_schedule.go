package route

import (
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// NodeProposed is an agent's subtask still waiting for the owner's go:
// no scheduler starts it (a chain parent's included).
const NodeProposed NodeState = "proposed"

// ReasonSubtasksWaiting is an agent subtask scheduler with nothing to
// start: its subtasks wait for the owner's go, a blocker, their turn or
// are under way.
const ReasonSubtasksWaiting = "subtasks-waiting"

// ReasonSubtasksSettled is a running parent whose agent subtasks are
// all settled (or wait for the owner's go), with no run of its own under
// way and no wake pending: nothing runs it any more, so it waits on the
// owner (familyStatus).
const ReasonSubtasksSettled = "subtasks-settled"

// agentSubtasks schedules the subtasks an agent created for a task that
// is no chain parent (a chain schedules its subtasks itself, sparing the
// proposals: plan): each approved one, created and never started, starts
// once the subtasks of its batch it is blocked by released it, by a
// start command naming the task as its chain parent, so the store
// admits it under the project's scheduler lock as a chain step: every
// one at once as slots allow in a project with parallel subtasks, else
// one at a time (no other agent subtask of the task under way). The
// subtask's own start decides the rest (its open Vikunja blockers queue
// it). A done parent still starts them: the owner's go on its proposals
// comes after it closed. A start makes the parent running
// (familyStatus): its work is under way. A task with none to start has
// no family, but one whose subtasks are all finished is closed as a
// complete chain is (agentDone), and a running one whose subtasks all
// settled waits on the owner (subtasksSettled), a finished one agentDone
// holds open (a label, its pull request) included.
func (r Router) agentSubtasks(proj profile.Project, st State, led Ledger) (FamilyDecision, bool) {
	parent, have := *st.Task, st.AgentSubtasks
	if have == nil || r.chainParent(parent) {
		return FamilyDecision{}, false
	}
	fd := r.family(run.VikunjaSubtasks, proj.Name)
	if r.agentDone(&fd, parent, have, led) {
		if fd.Reason == ReasonCompleteHeld {
			if sfd, ok := r.subtasksSettled(proj, parent, *have, led); ok {
				return sfd, true
			}
		}
		return fd, true
	}
	if !slices.ContainsFunc(have.Items, schedulable) {
		return r.subtasksSettled(proj, parent, *have, led)
	}
	agent, b := r.assignment(parent)
	if b != nil {
		agent = ""
	}
	settled := SettleSubtasks(have.Items)
	s := &Schedule{Parent: parent.ID, ProjectID: parent.ProjectID, Project: proj.Name, Parallel: proj.ParallelSubtasks}
	busy := slices.ContainsFunc(have.Items, func(a AgentSubtask) bool { return underWay(a, settled) })
	for _, a := range have.Items {
		if a.Subtask == 0 || a.State == ProposalRejected {
			continue
		}
		node := ScheduleNode{TaskID: a.Subtask, State: agentNode(a, settled, have.Items)}
		if node.State == "" && !proj.ParallelSubtasks && (busy || len(fd.Starts) > 0) {
			node.State = NodeWaitingTurn
		}
		if node.State == "" {
			node.State = NodeStarting
			fd.Starts = append(fd.Starts, Start{TaskID: a.Subtask, Agent: agent, Chain: parent.ID})
		}
		s.Nodes = append(s.Nodes, node)
	}
	fd.Schedule, fd.Outcome = s, Act
	if len(fd.Starts) == 0 {
		fd.Outcome, fd.Reason = Ignore, ReasonSubtasksWaiting
	}
	return fd, true
}

// subtasksSettled is the family of a parent the start of its agent
// subtasks made running, once none is left in flight: every one is
// settled or waits for the owner's go, no wake of it is pending (the
// wake's run takes it from running) and no run of its own, a post-merge
// step's included, is active (its end sets the status). It changes nothing but the status: the
// parent waits on the owner (ReasonSubtasksSettled).
func (r Router) subtasksSettled(proj profile.Project, parent event.Task, have AgentSubtasks, led Ledger) (FamilyDecision, bool) {
	if len(have.Items) == 0 || have.Wake != nil || led.TaskStatus(parent.ID) != StatusRunning {
		return FamilyDecision{}, false
	}
	settled := SettleSubtasks(have.Items)
	if slices.ContainsFunc(have.Items, func(a AgentSubtask) bool {
		return settled[a.ID] == "" && a.State != ProposalProposed
	}) {
		return FamilyDecision{}, false
	}
	if slices.ContainsFunc(led.TaskRuns(parent.ID, parentRunFamilies), func(rec RunRecord) bool { return rec.Active }) {
		return FamilyDecision{}, false
	}
	fd := r.family(run.VikunjaSubtasks, proj.Name)
	fd.Outcome, fd.Reason = Ignore, ReasonSubtasksSettled
	return fd, true
}

// parentRunFamilies are the families of a parent's own runs whose end
// sets its status: its task runs and its post-merge steps (a step run
// keeps it running: stepsStatus).
var parentRunFamilies = append(slices.Clone(run.TaskFamilies), run.PostMergeSteps)

// chainParent reports a task the chain family schedules.
func (r Router) chainParent(t event.Task) bool {
	l := r.Config.Policy.ChainLabel
	return l != "" && t.HasLabel(l)
}

// schedulable reports an approved subtask created and never started.
func schedulable(a AgentSubtask) bool {
	return a.State == ProposalApproved && a.Subtask != 0 && !a.Ran && (a.Status == "" || a.Status == StatusBacklog)
}

// underWay reports an agent subtask started and not settled.
func underWay(a AgentSubtask, settled map[int64]SubtaskOutcome) bool {
	return a.Subtask != 0 && settled[a.ID] == "" && (a.Ran || a.Status != "" && a.Status != StatusBacklog)
}

// agentNode is the node state of a created agent subtask, "" for one to
// start: proposed, finished once settled, in flight while under way,
// blocked while a subtask of its batch it waits for is not settled.
func agentNode(a AgentSubtask, settled map[int64]SubtaskOutcome, all []AgentSubtask) NodeState {
	switch {
	case a.State == ProposalProposed:
		return NodeProposed
	case settled[a.ID] != "":
		return NodeFinished
	case underWay(a, settled):
		return NodeInFlight
	case slices.ContainsFunc(a.BlockedBy, func(b int64) bool { return !settled[b].releases() }):
		return NodeBlocked
	}
	return ""
}

// proposalNode is the node state the chain gives sub when it is an
// agent's subtask the owner has not approved: proposed while waiting
// for the go, finished once rejected (its close as won't do pending).
func proposalNode(have *AgentSubtasks, sub int64) NodeState {
	if have == nil {
		return ""
	}
	a, ok := have.BySubtask(sub)
	switch {
	case !ok:
		return ""
	case a.State == ProposalProposed:
		return NodeProposed
	case a.State == ProposalRejected:
		return NodeFinished
	}
	return ""
}
