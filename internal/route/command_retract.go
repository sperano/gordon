package route

import (
	"slices"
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

// cmdRetract is a retract: the task's queued follow-ups (those of
// c.Comment only, when it names one) taken back before they start. The
// ledger's view may be stale, so the retraction re-checks each run under
// the admission lock and leaves one that started meanwhile. It reports
// whether the task is left with no live run answering it, so its status
// stops saying running.
func (r Router) cmdRetract(fd *FamilyDecision, t event.Task, c event.Command, led Ledger) bool {
	var queued []string
	live := false
	for _, rec := range led.TaskRuns(t.ID, run.TaskFamilies) {
		switch {
		case !rec.Active:
		case rec.Exists || !slices.Contains(followUpFamilies, rec.Family) || c.Comment != 0 && rec.Comment != c.Comment:
			live = true
		default:
			queued = append(queued, rec.Name)
		}
	}
	if len(queued) == 0 {
		refuse(fd, ReasonNothingQueued)
		return false
	}
	retract := action.New(action.RetractRun, action.VikunjaTask(t.ID), "")
	retract.Detail = strings.Join(queued, ",")
	fd.Outcome, fd.Actions = Act, append(fd.Actions, retract)
	return !live
}
