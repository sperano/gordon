package route

import (
	"cmp"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// chain runs the subtasks of a task carrying the chain label one at a
// time, in index order (subtask_chain.advance), from the parent's row
// status, its fresh state, its fresh subtasks and its comments. A chain
// steps while its row says it is under way (chainActiveStatuses): a start
// command or its card entering Doing (a drag is a start) starts it, a
// cancel command or its card leaving Doing for the backlog pauses it; no
// bucket is read but through the drag the ledger records. Every write is
// idempotent and every notice posted once (its recorded comment of
// Gordon's own), so concurrent or repeated decisions of one parent
// converge, and a subtask the chain already started is never started
// again: the owner stopping it holds the chain.
func (r Router) chain(proj profile.Project, st State, led Ledger, mv move) (FamilyDecision, bool) {
	p, parent := r.Config.Policy, *st.Task
	if p.ChainLabel == "" || !parent.HasLabel(p.ChainLabel) {
		return FamilyDecision{}, false
	}
	fd := r.family(run.VikunjaChain, proj.Name)
	started := chainStarted(mv)
	switch {
	case parent.Done:
		fd.Outcome, fd.Reason = Ignore, ReasonTaskDone
	case mv.left:
		r.pause(&fd, mv.status)
	case !started && !slices.Contains(chainActiveStatuses, mv.status):
		fd.Outcome, fd.Reason = Ignore, ReasonChainIdle
	case parent.HasLabel(p.DiscussLabel) || parent.HasLabel(p.NoAgentLabel):
		fd.Outcome, fd.Reason = Ignore, ReasonChainHeld
	case len(parent.OpenBlockers()) > 0:
		// A chain started while blocked waits queued: its blockers getting
		// done requeue it.
		fd.Outcome, fd.Reason = Ignore, ReasonBlocked
		if started {
			fd.Outcome = Act
		}
	default:
		agent, b := r.assignment(parent)
		if b != nil {
			fd.Outcome, fd.Reason = Act, b.reason
			fd.Actions = append(fd.Actions, action.Notice(action.VikunjaTask(parent.ID), notice.ChainNoAgent, ""))
			return fd, true
		}
		r.chainStep(&fd, parent, agent, st, led, started)
	}
	return fd, true
}

// chainStarted reports a drag that starts a chain: its card entered Doing
// while its row was not under way.
func chainStarted(mv move) bool {
	return mv.entered && !slices.Contains(chainActiveStatuses, mv.status)
}

// pause is a chain dragged back to the backlog: it acts, writing
// nothing, while the parent's row still shows it under way, so its
// status goes back to the backlog (chainStatus); a paused chain is
// ignored.
func (r Router) pause(fd *FamilyDecision, status string) {
	fd.Outcome, fd.Reason = Ignore, ReasonChainPaused
	if slices.Contains(chainActiveStatuses, status) {
		fd.Outcome = Act
	}
}

// chainActiveStatuses are the parent row statuses of a chain under way
// (chainStatus): stepping through its subtasks, held for the owner, or
// waiting for the tasks blocking it.
var chainActiveStatuses = []string{StatusQueued, StatusRunning, StatusWaitingOnYou}

// chainStep waits, starts the next subtask, or finishes (run_chain). A
// chain just started acts even when it only waits (its row goes running,
// or queued while every open subtask is blocked), so its next decisions
// step it; one with no subtasks is not started.
func (r Router) chainStep(fd *FamilyDecision, parent event.Task, agent string, st State, led Ledger, started bool) {
	subs := slices.SortedFunc(slices.Values(st.Subtasks), func(a, b event.Task) int {
		return cmp.Or(cmp.Compare(a.Index, b.Index), cmp.Compare(a.ID, b.ID))
	})
	pending := slices.DeleteFunc(slices.Clone(subs), func(t event.Task) bool { return t.Done })
	fd.Outcome = Act
	switch {
	case len(subs) == 0:
		fd.Reason = ReasonChainNoTasks
	case len(pending) == 0:
		fd.Reason = ReasonChainComplete
		r.complete(fd, parent, st)
	case slices.ContainsFunc(pending, func(t event.Task) bool { return r.inFlight(t, led) }):
		fd.Reason = ReasonChainWaiting
	default:
		if i := slices.IndexFunc(pending, r.startedBy(st.Comments)); i >= 0 {
			// Before the blocker filter: a stopped subtask holds the chain
			// even while blocked, so the next one does not start past it.
			fd.Actions = append(fd.Actions, action.Notice(action.VikunjaTask(parent.ID), notice.ChainStopped, itoa(pending[i].ID)))
			break
		}
		ready := slices.DeleteFunc(pending, func(t event.Task) bool { return len(t.OpenBlockers()) > 0 })
		if len(ready) == 0 {
			fd.Reason = ReasonBlocked
			break
		}
		r.next(fd, parent, ready[0], agent)
	}
	if len(fd.Actions) == 0 && len(fd.Starts) == 0 && (!started || fd.Reason == ReasonChainNoTasks) {
		fd.Outcome = Ignore
	}
}

// complete finishes a chain whose subtasks are all done. A nested chain
// (a parent of its own carries the chain label) closes itself after its
// notice, so the chain above counts it done and moves on; a top-level
// chain goes to review (its row: chainStatus) for the owner to look over
// and close. No card is moved.
func (r Router) complete(fd *FamilyDecision, parent event.Task, st State) {
	target := action.VikunjaTask(parent.ID)
	if r.nested(st) {
		note := action.Notice(target, notice.ChainDone, notice.ChainClosed)
		fd.Actions = append(fd.Actions, note, action.New(action.MarkDone, target, "").WaitFor(note))
		return
	}
	fd.Actions = append(fd.Actions, action.Notice(target, notice.ChainDone, ""))
}

// nested reports a chain that is itself a step of a chain: one of its
// fresh parents carries the chain label. Unread parents count as none.
func (r Router) nested(st State) bool {
	l := r.Config.Policy.ChainLabel
	return st.ParentsRead && slices.ContainsFunc(st.Parents, func(t event.Task) bool { return t.HasLabel(l) })
}

// inFlight reports an open subtask queued, running, in review or waiting
// on the owner: its row showing its start happened or waits (for its
// blockers, or a limit), or its pull request open. Its bucket is not
// read: the chain starts it by a command, not a move.
func (r Router) inFlight(t event.Task, led Ledger) bool {
	p := r.Config.Policy
	if p.PROpenLabel != "" && t.HasLabel(p.PROpenLabel) {
		return true
	}
	status := led.TaskStatus(t.ID)
	return status == StatusQueued || slices.Contains(startedStatuses, status)
}

// startedBy reports, for an open subtask, that the chain already started
// it (a trusted chain-started notice): no longer in flight, the owner
// stopped it.
func (r Router) startedBy(comments []event.TaskComment) func(event.Task) bool {
	p := r.Config.Policy
	return func(t event.Task) bool {
		return notice.ChainStartedFor(comments, p.VikunjaServiceUser, p.VikunjaWebURL, t.ID)
	}
}

// next hands the subtask to its parent's chain (subtask_chain.start): a
// start command of the subtask, with the parent's agent for a subtask
// that has none, or the chain held on it, waiting for the owner, on a
// no-agent subtask. The subtask's own decision of that command sets it up
// (the chain label when it has subtasks of its own, its agent, the
// parent's auto-merge label), starts it and posts the chain-started
// notice: cmdStart, then startRun or startChain.
func (r Router) next(fd *FamilyDecision, parent, sub event.Task, agent string) {
	p := r.Config.Policy
	if p.NoAgentLabel != "" && sub.HasLabel(p.NoAgentLabel) {
		fd.Actions = append(fd.Actions, action.Notice(action.VikunjaTask(parent.ID), notice.ChainWaiting, itoa(sub.ID)))
		return
	}
	fd.Starts = append(fd.Starts, Start{TaskID: sub.ID, Agent: agent, Chain: parent.ID})
}
