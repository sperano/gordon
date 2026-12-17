package route

import (
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/run"
)

// ReasonCompleteHeld is a parent whose subtasks are all finished that
// Gordon leaves open: a run of its own is live, its pull request is
// open, or it carries the no-agent or plan (discuss) label (closeHold);
// or, for a task its agent split (agentDone), its start waits (queued)
// or a wake of its agent is pending or fired and not decided yet
// (awaitsWake).
const ReasonCompleteHeld = "complete-held"

// chainComplete reports a chain whose subtasks are all finished (plan:
// done, archived with their row closed, or a proposal the owner
// rejected), with nodes their schedule. A held subtask (the owner
// stopped it, or it is archived with its row open), one in flight or
// one still to start keeps it going; a chain with no subtask read is
// never complete.
func (r Router) chainComplete(parent int64, st State, led Ledger) ([]planned, bool) {
	if len(st.Subtasks) == 0 {
		return nil, false
	}
	nodes := r.plan(parent, slices.SortedFunc(slices.Values(st.Subtasks), scheduleOrder), st, led)
	return nodes, !slices.ContainsFunc(nodes, func(p planned) bool { return p.node.State != NodeFinished })
}

// complete finishes a parent whose subtasks are all finished, at any
// level: the closed chain-done notice, then the parent marked done
// once the notice landed, so a closed card always says why; a chain
// above, if any, counts it done and moves on. A parent closeHold keeps
// open is left as it is. No card is moved.
func (r Router) complete(fd *FamilyDecision, parent event.Task, led Ledger) {
	fd.Outcome, fd.Reason = Act, ReasonChainComplete
	if r.closeHold(parent, led) {
		fd.Outcome, fd.Reason = Ignore, ReasonCompleteHeld
		return
	}
	target := action.VikunjaTask(parent.ID)
	note := action.Notice(target, notice.ChainDone, notice.ChainClosed)
	fd.Actions = append(fd.Actions, note, action.New(action.MarkDone, target, "").WaitFor(note))
}

// closeHold reports a finished parent Gordon does not close: a live run
// of its own (its agent's, a follow-up's or a wake's: run.TaskFamilies),
// its pull request open, or the no-agent or plan (discuss) label on it.
func (r Router) closeHold(parent event.Task, led Ledger) bool {
	p := r.Config.Policy
	live := slices.ContainsFunc(led.TaskRuns(parent.ID, run.TaskFamilies), func(rec RunRecord) bool { return rec.Active })
	return live || p.PROpenLabel != "" && parent.HasLabel(p.PROpenLabel) ||
		parent.HasLabel(p.DiscussLabel) || parent.HasLabel(p.NoAgentLabel)
}

// subtasksDone reports a task with subtasks, every one done in its
// fresh relations (won't do included).
func subtasksDone(t event.Task) bool {
	subs := t.Relations.Subtasks
	return len(subs) > 0 && !slices.ContainsFunc(subs, func(s event.Related) bool { return !s.Done })
}

// agentComplete reports a task that is no chain parent, split by its
// agent, whose subtasks (its agent's and the owner's) are all finished: every
// subtask in its fresh relations done (won't do included) or archived
// with its row closed, and no proposal of its agent left to decide or
// to create (proposed, approved and not created yet, or failed).
func agentComplete(parent event.Task, have *AgentSubtasks, led Ledger) bool {
	subs := parent.Relations.Subtasks
	if have == nil || len(have.Items) == 0 || len(subs) == 0 {
		return false
	}
	if slices.ContainsFunc(subs, func(s event.Related) bool { return !s.Done && !archivedClosed(s.ID, led) }) {
		return false
	}
	return !slices.ContainsFunc(have.Items, func(a AgentSubtask) bool {
		return a.State == ProposalProposed || a.State == ProposalFailed || a.State == ProposalApproved && a.Subtask == 0
	})
}

// awaitsWake reports a task whose agent asked to be woken once its
// subtasks settle: a wake pending, or one fired whose wake command is
// not decided yet (its run not recorded). Once that command is decided,
// the wake's run, while live, holds the task (closeHold); a run that
// ended, or a wake refused, no longer does.
func awaitsWake(parent int64, have *AgentSubtasks, led Ledger) bool {
	return have.Wake != nil || slices.ContainsFunc(have.Fired, func(w int64) bool {
		return !led.SeenDelivery(event.WakeCommand(parent, w).DeliveryKey())
	})
}

// agentDone finishes a task that is no chain parent once its subtasks
// are all finished (agentComplete), as a chain does (complete): its
// agent's subtasks start as a chain's (agentSubtasks), so they end as
// one. A task closed or archived, one whose start waits (queued), or
// one waiting for a wake (awaitsWake) is left as it is.
func (r Router) agentDone(fd *FamilyDecision, parent event.Task, have *AgentSubtasks, led Ledger) bool {
	if parent.Done || led.TaskArchived(parent.ID) || !agentComplete(parent, have, led) {
		return false
	}
	if awaitsWake(parent.ID, have, led) || led.TaskStatus(parent.ID) == StatusQueued {
		fd.Outcome, fd.Reason = Ignore, ReasonCompleteHeld
		return true
	}
	r.complete(fd, parent, led)
	return true
}
