package route

import (
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// ReasonTaskNotStarted refuses a do on an open task not started: the
// start command starts it, and a do follows up its work once it has.
const ReasonTaskNotStarted = "task-not-started"

// ReasonNoMessageID refuses a do whose delivery names no inbox row: the
// message has no id to name its run after.
const ReasonNoMessageID = "message-without-id"

// cmdDo routes a do command: the owner's message sent through Gordon,
// the only way a task gets an owner request now that imported comments
// are not routed. It is decided on the fresh task, and the message is
// always work on the task's run: on a task started (its row running, in
// review, ready to merge or waiting on the owner) or whose pull request is open, a
// follow-up of its work on its branch (followsUp), a run named after the
// message (its inbox row), which queues behind the task's responder, is
// retracted and counts against the limits. On any other task it is
// refused, writing nothing: a closed task (done or won't do,
// ReasonTaskDone), where the owner asks or files a new task, and an open
// task not started (backlog, or queued for its blockers,
// ReasonTaskNotStarted), which only the start command starts. No comment
// exists to react to, and a refusal is the decision's reason.
func (r Router) cmdDo(ev event.Event, proj profile.Project, t event.Task, led Ledger) Decision {
	if ev.InboxID <= 0 {
		fd := r.family(run.TaskFollowUp, proj.Name)
		fd.Outcome, fd.Reason = Reject, ReasonNoMessageID
		return Decision{Families: []FamilyDecision{fd}}
	}
	if !r.followsUp(t, led) {
		fd := r.family(run.TaskCommand, proj.Name)
		reason := ReasonTaskNotStarted
		if t.Done {
			reason = ReasonTaskDone
		}
		refuse(&fd, reason)
		return Decision{Families: []FamilyDecision{fd}}
	}
	fd := r.family(run.TaskFollowUp, proj.Name)
	if b := r.agentBlocker(t); b != nil {
		fd.Outcome, fd.Reason = b.outcome, b.reason
	} else {
		r.followUp(&fd, led, proj, t, request{message: ev.InboxID})
	}
	return Decision{Families: []FamilyDecision{fd}, StatusChange: followUpStatus(t, fd)}
}

// followsUp reports a task whose do is a follow-up of its work: open,
// and its start happened (its row running, in review, ready to merge or
// waiting on the owner) or its pull request is open. A do on any other
// task is refused (cmdDo).
func (r Router) followsUp(t event.Task, led Ledger) bool {
	return !t.Done && (slices.Contains(startedStatuses, led.TaskStatus(t.ID)) || t.HasLabel(r.Config.Policy.PROpenLabel))
}
