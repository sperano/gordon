package route

import (
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
)

// ReasonBlockerDone is the update of a task waiting for no start whose
// last open blocker got done: Gordon posts the blocker-done notice and
// starts nothing.
const ReasonBlockerDone = "blocker-done"

// blockerDoneStatuses are the row statuses of a task told its last
// blocker is done: one waiting on the owner (its run ended before it was
// blocked) or in the backlog. A queued one starts instead (waitingStart);
// one running or in review is under way.
var blockerDoneStatuses = []string{StatusWaitingOnYou, StatusBacklog}

// blockerDone posts, on a task waiting for no start, the blocker-done
// notice of the blocker whose getting done requeued it (the requeue's
// Blocker), once nothing blocks it any more. The fresh task decides: the
// blocker must be among its blockers and done, and none of them open.
// The notice invites a start, so a task no start would run says nothing:
// one startBlocker holds (done, no-agent, a chain parent, whose chain
// moves on by itself, no agent assignee) or startMode refused (an ops
// target unknown or not covering its project). An archived task moves
// no more. The notice's key names the blocker, so a requeue decided
// twice posts it once. It reports whether it posted.
func (r Router) blockerDone(fd *FamilyDecision, ev event.Event, t event.Task, led Ledger, status, refused string) bool {
	s := ev.OnTask.Synthetic
	if s == nil || s.Blocker <= 0 || refused != "" || r.startBlocker(t) != nil ||
		!slices.Contains(blockerDoneStatuses, status) || led.TaskArchived(t.ID) || len(t.OpenBlockers()) > 0 {
		return false
	}
	if !slices.ContainsFunc(t.Relations.BlockedBy, func(b event.Related) bool { return b.ID == s.Blocker && b.Done }) {
		return false
	}
	fd.Outcome, fd.Reason = Act, ReasonBlockerDone
	fd.Actions = append(fd.Actions, action.Notice(action.Task(t.ID), notice.BlockerDone, itoa(s.Blocker)))
	return true
}
