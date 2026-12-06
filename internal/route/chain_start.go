package route

import (
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
)

// chainStart reports a start that starts a chain rather than a run: a
// chain parent (the chain label, not discuss), or a chain step (parent,
// the chain starting it, is not 0) with subtasks of its own, which runs
// as a chain too.
func (r Router) chainStart(t event.Task, parent int64) bool {
	p := r.Config.Policy
	if p.ChainLabel == "" || t.HasLabel(p.DiscussLabel) {
		return false
	}
	return t.HasLabel(p.ChainLabel) || parent != 0 && len(t.Relations.Subtasks) > 0
}

// startChain starts a chain from its row: the agent assigned when it has
// none, then the row running (commandStatus), or queued while a task
// blocking it is open, whose getting done requeues it. Its own decision
// is requeued so its chain steps; when the start assigns the agent, the
// update the assignment causes decides it instead, so the chain never
// reads itself before its agent is set. A chain step (parent not 0) also
// gets the chain label, its parent's auto-merge label and the parent's
// chain-started notice, queued in the decision that makes it running, or
// queued while it waits for its blockers (the chain counts a queued step
// in flight: inFlight). It reports the requeue.
func (r Router) startChain(fd *FamilyDecision, t event.Task, agent, fallback string, parent int64) bool {
	p, target := r.Config.Policy, action.VikunjaTask(t.ID)
	_, assign, ok := r.startAgent(fd, t, agent, fallback)
	if !ok {
		return false
	}
	var steps []action.Action
	if parent != 0 && !t.HasLabel(p.ChainLabel) {
		steps = append(steps, action.New(action.AddLabel, target, p.ChainLabel))
	}
	if assign != nil {
		steps = append(steps, *assign)
	}
	steps = append(steps, r.chainSync(t, parent)...)
	blocked := len(t.OpenBlockers()) > 0
	if parent != 0 {
		steps = append(steps, chainStartedNotice(parent, t.ID))
	}
	fd.Outcome, fd.Reason, fd.Actions = Act, ReasonChainStart, chained(steps)
	if blocked {
		fd.Reason = ReasonBlocked
	}
	return assign == nil && !blocked
}

// chainSync is a chain step's sync of its parent's auto-merge label, when
// the policy has one with its trusted creator; none for a task no chain
// starts (parent 0).
func (r Router) chainSync(t event.Task, parent int64) []action.Action {
	p := r.Config.Policy
	if parent == 0 || p.AutoMergeLabel == "" || p.AutoMergeLabelCreator == "" {
		return nil
	}
	sync := action.New(action.SyncLabel, action.VikunjaTask(t.ID), p.AutoMergeLabel)
	sync.Detail = itoa(parent)
	return []action.Action{sync}
}

// chainStartedNotice is the parent's notice that its chain started the
// subtask sub.
func chainStartedNotice(parent, sub int64) action.Action {
	return action.Notice(action.VikunjaTask(parent), notice.ChainStarted, itoa(sub))
}

// chained makes each action wait for the one before it.
func chained(steps []action.Action) []action.Action {
	for i := 1; i < len(steps); i++ {
		steps[i] = steps[i].WaitFor(steps[i-1])
	}
	return steps
}
