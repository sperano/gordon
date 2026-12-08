package route

import (
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
)

// ReasonChainStuck is a chain with nothing in flight and nothing to
// start, held by a subtask the owner stopped or that carries no-agent, or
// by a blocked-by cycle: it waits on the owner.
const ReasonChainStuck = "subtasks-held"

// ReasonChainArchived is a chain kept by an archived task whose row is
// open (the Vikunja import archives the open tasks of a project Gordon
// does not route): a subtask Gordon can never start, or a task blocking
// one. It waits on the owner, who closes or unarchives it.
const ReasonChainArchived = "subtask-archived-open"

// planned is one subtask of a chain step: its node and whether it carries
// the no-agent label.
type planned struct {
	task    event.Task
	node    ScheduleNode
	noAgent bool
	// archived is a subtask archived with its row open (held: Gordon
	// can never start it); waitsOnArchived, one blocked by such a task.
	archived, waitsOnArchived bool
}

// chainStep waits, starts subtasks, or finishes (run_chain). A chain
// just started acts even when it only waits (its row goes running, or
// queued while every open subtask is blocked), so its next decisions step
// it; one with no subtasks is not started. Its schedule (the subtasks'
// nodes) is the family's, which the store records and whose starts it
// admits.
func (r Router) chainStep(fd *FamilyDecision, proj profile.Project, parent event.Task, agent string, st State, led Ledger, started bool) {
	subs := slices.SortedFunc(slices.Values(st.Subtasks), scheduleOrder)
	fd.Outcome = Act
	switch {
	case len(subs) == 0:
		fd.Reason = ReasonChainNoTasks
	default:
		nodes := r.plan(subs, st, led)
		if !slices.ContainsFunc(nodes, func(p planned) bool { return p.node.State != NodeFinished }) {
			fd.Reason = ReasonChainComplete
			r.complete(fd, parent, st)
		} else if proj.ParallelSubtasks {
			r.stepParallel(fd, parent, agent, nodes)
		} else {
			r.stepSequential(fd, parent, agent, nodes)
		}
		fd.Schedule = schedule(parent, proj, nodes)
	}
	// One kept by an archived open task acts, writing nothing, so its
	// row shows it waits on the owner: nothing else will wake it.
	if len(fd.Actions) == 0 && len(fd.Starts) == 0 && (!started || fd.Reason == ReasonChainNoTasks) &&
		fd.Reason != ReasonChainArchived {
		fd.Outcome = Ignore
	}
}

// schedule is the chain's schedule of its planned subtasks.
func schedule(parent event.Task, proj profile.Project, nodes []planned) *Schedule {
	s := &Schedule{Parent: parent.ID, ProjectID: parent.ProjectID, Project: proj.Name,
		Parallel: proj.ParallelSubtasks, Nodes: make([]ScheduleNode, len(nodes))}
	for i, p := range nodes {
		s.Nodes[i] = p.node
	}
	return s
}

// plan classifies the subtasks, in schedule order: finished (done, or
// archived with its row closed), in flight, held (archived with its row
// open, or the chain started it and the owner stopped it), blocked by an
// open task (an archived one with its row open included), or startable
// (no state yet: the step decides); the step then marks the blocked ones
// on a cycle (deadlocks).
func (r Router) plan(subs []event.Task, st State, led Ledger) []planned {
	stopped, noAgent := r.startedBy(st.Comments), r.Config.Policy.NoAgentLabel
	out := make([]planned, len(subs))
	for i, t := range subs {
		t = closedArchivedAsDone(t, led)
		out[i] = planned{task: t, node: ScheduleNode{TaskID: t.ID}, noAgent: noAgent != "" && t.HasLabel(noAgent)}
		switch proposal := proposalNode(st.AgentSubtasks, t.ID); {
		case proposal != "":
			out[i].node.State = proposal
		case t.Done:
			out[i].node.State = NodeFinished
		case r.inFlight(t, led):
			out[i].node.State = NodeInFlight
		case led.TaskArchived(t.ID):
			out[i].node.State, out[i].archived = NodeHeld, true
		case stopped(t):
			out[i].node.State = NodeHeld
		}
	}
	for i := range out {
		p := &out[i]
		if p.node.State != "" {
			continue
		}
		if p.node.WaitingOn = openIDs(p.task); len(p.node.WaitingOn) > 0 {
			p.node.State = NodeBlocked
			p.waitsOnArchived = slices.ContainsFunc(p.node.WaitingOn, led.TaskArchived)
		}
	}
	return out
}

// closedArchivedAsDone is subtask t as the schedule reads it: an archived
// task whose row is closed (done or won't do: the Vikunja import's tasks
// done in Vikunja) is a done one, read-only, which the chain never
// starts; so is such a task blocking t, which unblocks it. An archived
// task whose row is open stays open: it holds or blocks.
func closedArchivedAsDone(t event.Task, led Ledger) event.Task {
	t.Done = t.Done || archivedClosed(t.ID, led)
	if !slices.ContainsFunc(t.Relations.BlockedBy, func(b event.Related) bool { return !b.Done && archivedClosed(b.ID, led) }) {
		return t
	}
	t.Relations.BlockedBy = slices.Clone(t.Relations.BlockedBy)
	for i, b := range t.Relations.BlockedBy {
		t.Relations.BlockedBy[i].Done = b.Done || archivedClosed(b.ID, led)
	}
	return t
}

// archivedClosed reports a task archived with its row closed.
func archivedClosed(id int64, led Ledger) bool {
	if !led.TaskArchived(id) {
		return false
	}
	status := led.TaskStatus(id)
	return status == StatusDone || status == StatusWontDo
}

// archivedHold reports a chain kept by an archived open task: a held
// archived subtask, or a subtask blocked by one.
func archivedHold(nodes []planned) bool {
	return slices.ContainsFunc(nodes, func(p planned) bool {
		return p.archived || p.node.State == NodeBlocked && p.waitsOnArchived
	})
}

// deadlocks marks the startable or blocked subtasks on a blocked-by cycle
// that no member in flight will break (a member running finishes and
// unblocks the rest) as cycle nodes, and returns those cycles' notices on
// the parent, one per cycle (its sorted members), each posted once.
func (r Router) deadlocks(parent int64, nodes []planned) []action.Action {
	var open []event.Task
	for _, p := range nodes {
		if p.node.State != NodeFinished {
			open = append(open, p.task)
		}
	}
	var out []action.Action
	for _, c := range cycles(open) {
		if slices.ContainsFunc(nodes, func(p planned) bool {
			return p.node.State == NodeInFlight && slices.Contains(c, p.task.ID)
		}) {
			continue
		}
		for i := range nodes {
			if s := nodes[i].node.State; slices.Contains(c, nodes[i].task.ID) && (s == "" || s == NodeBlocked) {
				nodes[i].node.State = NodeCycle
			}
		}
		out = append(out, action.Notice(action.VikunjaTask(parent), notice.ChainCycle, notice.CycleDetail(c)))
	}
	return out
}

// stepSequential is the chain as it always ran: while a subtask is in
// flight it waits; a subtask the owner stopped holds it; otherwise the
// first startable subtask starts, or, carrying no-agent, holds it for
// the owner. Every other startable subtask waits its turn.
func (r Router) stepSequential(fd *FamilyDecision, parent event.Task, agent string, nodes []planned) {
	fd.Actions = append(fd.Actions, r.deadlocks(parent.ID, nodes)...)
	first := -1
	switch {
	case slices.ContainsFunc(nodes, nodeIs(NodeInFlight)):
		fd.Reason = ReasonChainWaiting
	case slices.ContainsFunc(nodes, nodeIs(NodeHeld)):
		// Before the blocked ones: a stopped subtask holds the chain even
		// while blocked, so the next one does not start past it.
		i := slices.IndexFunc(nodes, nodeIs(NodeHeld))
		if nodes[i].archived {
			fd.Reason = ReasonChainArchived
			break
		}
		fd.Actions = append(fd.Actions, action.Notice(action.VikunjaTask(parent.ID), notice.ChainStopped, itoa(nodes[i].task.ID)))
	default:
		first = slices.IndexFunc(nodes, func(p planned) bool { return p.node.State == "" || p.node.State == NodeProposed })
	}
	if first >= 0 && nodes[first].node.State == NodeProposed {
		// A sequential chain waits at a proposal for the owner's go.
		first, fd.Reason = -1, ReasonChainStuck
	}
	switch {
	case first >= 0 && r.next(fd, parent, nodes[first].task, agent):
		nodes[first].node.State = NodeStarting
	case first >= 0:
		nodes[first].node.State = NodeHeld
	case fd.Reason == "" && archivedHold(nodes):
		fd.Reason = ReasonChainArchived
	case fd.Reason == "" && len(fd.Actions) == 0:
		fd.Reason = ReasonBlocked
	case fd.Reason == "" && !slices.ContainsFunc(nodes, nodeIs(NodeHeld)):
		fd.Reason = ReasonChainStuck
	}
	for i := range nodes {
		if nodes[i].node.State == "" {
			nodes[i].node.State = NodeWaitingTurn
		}
	}
}

// stepParallel starts every startable subtask (a no-agent one is held
// for the owner instead), in schedule order: the store admits as many as
// the project's free slots allow. A subtask the owner stopped is held
// (its notice once), and the subtasks it blocks wait for it; the others
// go on. The chain runs while a subtask starts or is in flight, waits on
// the owner when only held or cycle subtasks keep it, and is queued while
// its subtasks wait only for open blockers.
func (r Router) stepParallel(fd *FamilyDecision, parent event.Task, agent string, nodes []planned) {
	fd.Actions = append(fd.Actions, r.deadlocks(parent.ID, nodes)...)
	for i := range nodes {
		p := &nodes[i]
		switch p.node.State {
		case NodeHeld:
			if !p.archived {
				fd.Actions = append(fd.Actions, action.Notice(action.VikunjaTask(parent.ID), notice.ChainStopped, itoa(p.task.ID)))
			}
		case "":
			p.node.State = NodeStarting
			if !r.next(fd, parent, p.task, agent) {
				p.node.State = NodeHeld
			}
		}
	}
	switch {
	case len(fd.Starts) > 0:
	case slices.ContainsFunc(nodes, nodeIs(NodeInFlight)):
		fd.Reason = ReasonChainWaiting
	case slices.ContainsFunc(nodes, func(p planned) bool { return p.node.State == NodeHeld && !p.archived }) ||
		slices.ContainsFunc(nodes, nodeIs(NodeCycle)) || slices.ContainsFunc(nodes, nodeIs(NodeProposed)):
		fd.Reason = ReasonChainStuck
	case archivedHold(nodes):
		fd.Reason = ReasonChainArchived
	default:
		fd.Reason = ReasonBlocked
	}
}

// nodeIs matches a planned subtask in state s.
func nodeIs(s NodeState) func(planned) bool {
	return func(p planned) bool { return p.node.State == s }
}
