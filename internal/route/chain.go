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
// time, in index order (subtask_chain.advance), from the parent's fresh
// state, its fresh subtasks and its comments. Every write is idempotent
// and every notice posted once (its marker on a comment of Gordon's own),
// so concurrent or repeated decisions of one parent converge, and a
// subtask the chain already started is never moved again: the owner
// stopping it (dragging it back) holds the chain.
func (r Router) chain(proj profile.Project, st State, led Ledger) (FamilyDecision, bool) {
	p, parent := r.Config.Policy, *st.Task
	if p.ChainLabel == "" || !parent.HasLabel(p.ChainLabel) {
		return FamilyDecision{}, false
	}
	fd := r.family(run.VikunjaChain, proj.Name)
	target := action.VikunjaTask(parent.ID)
	switch {
	case parent.Done:
		fd.Outcome, fd.Reason = Ignore, ReasonTaskDone
	case p.BacklogBucket != "" && parent.InBucket(p.BacklogBucket) && !parent.InBucket(p.DoingBucket):
		r.pause(&fd, led.TaskStatus(parent.ID))
	case !parent.InBucket(p.DoingBucket):
		fd.Outcome, fd.Reason = Ignore, ReasonNotInDoing
	case parent.HasLabel(p.DiscussLabel) || parent.HasLabel(p.NoAgentLabel):
		fd.Outcome, fd.Reason = Ignore, ReasonChainHeld
	case len(parent.OpenBlockers()) > 0:
		fd.Outcome, fd.Reason = Ignore, ReasonBlocked
	default:
		agent, b := r.assignment(parent)
		if b != nil {
			fd.Outcome, fd.Reason = Act, b.reason
			fd.Actions = append(fd.Actions, action.Notice(target, notice.ChainNoAgent, ""))
			return fd, true
		}
		r.chainStep(&fd, parent, agent, st, led)
	}
	return fd, true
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
// (chainStatus): stepping through its subtasks or held for the owner.
var chainActiveStatuses = []string{StatusQueued, StatusRunning, StatusWaitingOnYou}

// chainStep waits, starts the next subtask, or finishes (run_chain).
func (r Router) chainStep(fd *FamilyDecision, parent event.Task, agent string, st State, led Ledger) {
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
	if len(fd.Actions) == 0 {
		fd.Outcome = Ignore
	}
}

// complete finishes a chain whose subtasks are all done. A nested chain
// (a parent of its own carries the chain label) closes itself after its
// notice, so the chain above counts it done and moves on; a top-level
// chain moves to Review for the owner to look over and close.
func (r Router) complete(fd *FamilyDecision, parent event.Task, st State) {
	p, target := r.Config.Policy, action.VikunjaTask(parent.ID)
	if r.nested(st) {
		note := action.Notice(target, notice.ChainDone, notice.ChainClosed)
		fd.Actions = append(fd.Actions, note, action.New(action.MarkDone, target, "").WaitFor(note))
		return
	}
	fd.Actions = append(fd.Actions, action.Notice(target, notice.ChainDone, ""))
	if p.ReviewBucket != "" && !parent.InBucket(p.ReviewBucket) {
		fd.Actions = append(fd.Actions, action.New(action.MoveBucket, target, p.ReviewBucket))
	}
}

// nested reports a chain that is itself a step of a chain: one of its
// fresh parents carries the chain label. Unread parents count as none.
func (r Router) nested(st State) bool {
	l := r.Config.Policy.ChainLabel
	return st.ParentsRead && slices.ContainsFunc(st.Parents, func(t event.Task) bool { return t.HasLabel(l) })
}

// inFlight reports an open subtask running, in review or stuck on its
// way: its card in Doing or Review (where the chain put it), its pull
// request open, or its row showing its start happened.
func (r Router) inFlight(t event.Task, led Ledger) bool {
	p := r.Config.Policy
	for _, b := range []string{p.DoingBucket, p.ReviewBucket} {
		if b != "" && t.InBucket(b) {
			return true
		}
	}
	if p.PROpenLabel != "" && t.HasLabel(p.PROpenLabel) {
		return true
	}
	return slices.Contains(startedStatuses, led.TaskStatus(t.ID))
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

// next hands the subtask to its agent (subtask_chain.start), or holds the
// chain on it, waiting for the owner, on a no-agent subtask. The subtask gets the chain label
// first when it has subtasks of its own, then its agent and the parent's
// auto-merge label, and only then moves to Doing: the move is what starts
// its run, which must see all three.
func (r Router) next(fd *FamilyDecision, parent, sub event.Task, agent string) {
	p, ptarget, starget := r.Config.Policy, action.VikunjaTask(parent.ID), action.VikunjaTask(sub.ID)
	detail := itoa(sub.ID)
	if p.NoAgentLabel != "" && sub.HasLabel(p.NoAgentLabel) {
		fd.Actions = append(fd.Actions, action.Notice(ptarget, notice.ChainWaiting, detail))
		return
	}
	var steps []action.Action
	if len(sub.Relations.Subtasks) > 0 && !sub.HasLabel(p.ChainLabel) {
		steps = append(steps, action.New(action.AddLabel, starget, p.ChainLabel))
	}
	if own := r.agents(sub); len(own) == 0 {
		steps = append(steps, action.New(action.Assign, starget, agent))
	}
	if p.AutoMergeLabel != "" && p.AutoMergeLabelCreator != "" {
		sync := action.New(action.SyncLabel, starget, p.AutoMergeLabel)
		sync.Detail = itoa(parent.ID)
		steps = append(steps, sync)
	}
	steps = append(steps, action.New(action.MoveBucket, starget, p.DoingBucket),
		action.Notice(ptarget, notice.ChainStarted, detail))
	for i := 1; i < len(steps); i++ {
		steps[i] = steps[i].WaitFor(steps[i-1])
	}
	fd.Actions = append(fd.Actions, steps...)
}
