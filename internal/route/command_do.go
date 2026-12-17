package route

import (
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// ReasonNoMessageID refuses a do whose delivery names no inbox row: the
// message has no id to name its run after.
const ReasonNoMessageID = "message-without-id"

// cmdDo routes a do command: the owner's message sent through Gordon,
// the only way a task gets an owner request now that imported comments
// are not routed. It is decided on the fresh task, and the message is
// always work on the task: on a task started (its row running, in review
// or waiting on the owner) or whose pull request is open, a follow-up of
// its work on its branch (followsUp), a run named after the message
// (its inbox row), which queues behind the task's responder, is
// retracted and counts against the limits; on any other open task (not
// started: backlog, or queued for its blockers), the task's start,
// decided exactly as the start command is (cmdStart: the agent assigned,
// a chain started, blockers waited for, a proposal not yet approved
// refused), whose implementation run reads the message in the task's
// transcript as part of the spec; on a closed task (done or won't do),
// refused as a start is (task-done): the owner asks, or files a new
// task. No comment exists to react to, and a refusal is the decision's
// reason rather than an unanswered notice.
func (r Router) cmdDo(ev event.Event, proj profile.Project, t event.Task, st State, led Ledger) Decision {
	if ev.InboxID <= 0 {
		fd := r.family(run.TaskFollowUp, proj.Name)
		fd.Outcome, fd.Reason = Reject, ReasonNoMessageID
		return Decision{Families: []FamilyDecision{fd}}
	}
	if !r.followsUp(t, led) {
		c := *ev.Command
		c.Name = event.CommandStart
		res := r.runCommand(c, proj, t, st, led)
		res.status = r.commandStatus(c, proj, t, res)
		return r.commandDecision(ev, res)
	}
	fd := r.family(run.TaskFollowUp, proj.Name)
	if b := r.agentBlocker(t); b != nil {
		fd.Outcome, fd.Reason = b.outcome, b.reason
	} else {
		r.followUp(&fd, led, proj, t, request{message: ev.InboxID})
	}
	return Decision{Families: []FamilyDecision{fd}, StatusChange: r.followUpStatus(proj, t, fd)}
}

// followsUp reports a task whose do is a follow-up of its work: open,
// and its start happened (its row running, in review, ready to merge or
// waiting on the owner) or its pull request is open. A do on any other
// task is its start (cmdDo).
func (r Router) followsUp(t event.Task, led Ledger) bool {
	return !t.Done && (slices.Contains(startedStatuses, led.TaskStatus(t.ID)) || t.HasLabel(r.Config.Policy.PROpenLabel))
}
