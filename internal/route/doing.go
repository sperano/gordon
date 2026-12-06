package route

import (
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// inDoing reports an undone card in the Doing bucket: what an entry into
// Doing counts.
func (r Router) inDoing(t event.Task) bool {
	b := r.Config.Policy.DoingBucket
	return b != "" && !t.Done && t.InBucket(b)
}

// move is how an update moved a task's card, from the Doing state the
// ledger last recorded, and the task row's status: the drag commands
// read only these.
type move struct {
	// mark is the task's Doing state as of the fresh state, which the
	// store records.
	mark DoingMark
	// entered is a card in Doing that the ledger last saw elsewhere: a
	// start.
	entered bool
	// left is a card the ledger last saw in Doing, now in the backlog
	// and in no Doing bucket: a cancel.
	left bool
	// status is the task row's status, "" without a row.
	status string
}

// move reads how the fresh task's card moved since the last recorded
// update.
func (r Router) move(t event.Task, led Ledger) move {
	last := led.DoingEntry(t.ID)
	mv := move{mark: DoingMark{TaskID: t.ID, Entry: last.Entry, InDoing: r.inDoing(t)}, status: led.TaskStatus(t.ID)}
	switch {
	case mv.mark.InDoing && !last.InDoing:
		mv.mark.Entry++
		mv.entered = true
	case last.InDoing && r.dragged(t):
		mv.left = true
	}
	return mv
}

// doingUnassigned explains a card that just entered Doing with no agent
// user assigned, which would otherwise start nothing silently: one notice
// per entry (keyed by it) and the action-needed label. A task the start
// skips for another reason gets none: done, already in progress,
// no-agent, or a chain parent (whose own no-agent notice says it).
func (r Router) doingUnassigned(proj profile.Project, t event.Task, mv move) (FamilyDecision, bool) {
	if !mv.entered {
		return FamilyDecision{}, false
	}
	if b := r.startBlocker(t, mv.status); b == nil || b.reason != ReasonNoAgentAssignee {
		return FamilyDecision{}, false
	}
	p, fd, target := r.Config.Policy, r.family(run.VikunjaDoingUnassigned, proj.Name), action.VikunjaTask(t.ID)
	post := action.Notice(target, notice.DoingUnassigned, strconv.Itoa(mv.mark.Entry))
	fd.Outcome, fd.Reason, fd.Actions = Act, ReasonNoAgentAssignee, []action.Action{post}
	if l := p.ActionNeededLabel; l != "" && !t.HasLabel(l) {
		label := action.New(action.AddLabel, target, l)
		label.Detail = DetailUnlessDone
		fd.Actions = append(fd.Actions, label.WaitFor(post))
	}
	return fd, true
}

// blockerWait explains a start that waits for the open tasks blocking it,
// which would otherwise start nothing silently until the last one is
// done: one notice per Doing entry (keyed by it), listing the blockers
// open when it is posted. A label-mode run is submitted blocked (its pod
// waits), and a start skipped for any other reason is not blocked, so
// neither gets one.
func (r Router) blockerWait(proj profile.Project, t event.Task, start FamilyDecision, mark DoingMark) (FamilyDecision, bool) {
	if start.Outcome != Ignore || start.Reason != ReasonBlocked {
		return FamilyDecision{}, false
	}
	fd := r.family(run.VikunjaBlockerWait, proj.Name)
	fd.Outcome, fd.Reason = Act, ReasonBlocked
	fd.Actions = []action.Action{action.Notice(action.VikunjaTask(t.ID), notice.BlockerWait, strconv.Itoa(mark.Entry))}
	return fd, true
}
