package route

import (
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/run"
)

// ReasonNothingQueued refuses a retract with no queued message to take
// back (none, or not the one named).
const ReasonNothingQueued = "nothing-queued"

// followUpFamilies are the runs an owner's message on a Vikunja task
// starts: the ones a retract takes back.
var followUpFamilies = []run.Family{run.VikunjaFollowUp, run.VikunjaFollowUpAnswer, run.VikunjaFollowUpDiscuss}

// retracts reports whether retract c takes back the queued follow-up rec:
// the one answering the Vikunja comment or the Gordon message it names,
// every one when it names neither.
func retracts(c event.Command, rec RunRecord) bool {
	switch {
	case c.Comment != 0:
		return rec.Comment == c.Comment
	case c.Message != 0:
		return rec.Message == c.Message
	}
	return true
}

// cmdRetract is a retract: the task's queued follow-ups (those of
// c.Comment or c.Message only, when it names one) taken back before they
// start. The
// ledger's view may be stale, so the retraction re-checks each run under
// the admission lock and leaves one that started meanwhile; the
// retraction, not the router, moves the task's status once it is left
// with no run answering it (submit.Retractor).
func (r Router) cmdRetract(fd *FamilyDecision, t event.Task, c event.Command, led Ledger) {
	var queued []string
	for _, rec := range led.TaskRuns(t.ID, followUpFamilies) {
		if rec.Active && !rec.Exists && retracts(c, rec) {
			queued = append(queued, rec.Name)
		}
	}
	if len(queued) == 0 {
		refuse(fd, ReasonNothingQueued)
		return
	}
	retract := action.New(action.RetractRun, action.VikunjaTask(t.ID), "")
	retract.Detail = strings.Join(queued, ",")
	fd.Outcome, fd.Actions = Act, append(fd.Actions, retract)
}
