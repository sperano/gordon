package route

import (
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
)

// ReasonNoMessageID refuses a do whose delivery names no inbox row: the
// message has no id to name its run after.
const ReasonNoMessageID = "message-without-id"

// cmdDo routes a do command: the owner's message sent through Gordon
// instead of as a Vikunja comment. It is decided as a `/gordon` comment
// on the fresh task is (taskComment): the same blockers (a closed task
// answered), the same mode
// (followUpMode), the same follow-up run and status change, so it queues
// behind the task's responder, is retracted and counts against the
// limits like a comment's. Its inbox row is the message: that row's id
// names the run in place of a comment id. No comment exists to react to,
// and a refusal is the decision's reason rather than an unanswered notice
// on the Vikunja task, where the message was not sent.
func (r Router) cmdDo(ev event.Event, proj profile.Project, t event.Task, led Ledger) Decision {
	family, mode := r.followUpMode(t, led)
	fd := r.family(family, proj.Name)
	switch b := r.requestBlocker(t, t); {
	case ev.InboxID <= 0:
		fd.Outcome, fd.Reason = Reject, ReasonNoMessageID
	case b != nil:
		fd.Outcome, fd.Reason = b.outcome, b.reason
	default:
		r.followUp(&fd, led, proj, t, request{message: ev.InboxID}, mode)
	}
	return Decision{Families: []FamilyDecision{fd}, StatusChange: r.followUpStatus(proj, t, fd)}
}
