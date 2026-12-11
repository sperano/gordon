package route

import (
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

// ReasonTaskDeleted is a delete of a task already deleted: it changes
// nothing.
const ReasonTaskDeleted = "task-deleted"

// cmdDelete deletes a task filed by mistake: its live runs cancelled, its
// open agent pull request (the latest Gordon linked to it) closed once
// they are, and an open task closed as won't do as cmdClose closes it;
// the decision's status change then marks its row deleted (commandStatus),
// which the board, the list and the inbox leave out. A task done already
// keeps its status and Vikunja card. Each write but the cancel-run has
// a key ending with the command's, so a redelivered delete writes it once;
// the cancel-run is keyed by the task, as every cancel is. A task deleted already
// is a duplicate; an archived one is refused before (runCommand).
func (r Router) cmdDelete(fd *FamilyDecision, c event.Command, t event.Task, pr *event.PullRequest, led Ledger) {
	if led.TaskDeleted(t.ID) {
		fd.Outcome, fd.Reason = Duplicate, ReasonTaskDeleted
		return
	}
	fd.Outcome = Act
	var cancel *action.Action
	if live := liveRuns(t, led); len(live) > 0 {
		a := r.cancelRuns(fd, t, live)
		cancel = &a
	}
	if pr != nil && pr.State == event.PullRequestOpen {
		fd.Actions = append(fd.Actions, waitingFor(keyed(action.New(action.ClosePullRequest,
			action.PullRequest(pr.Repository, pr.Number), ""), c), cancel))
	}
	if t.Done {
		return
	}
	target := action.VikunjaTask(t.ID)
	label := waitingFor(keyed(action.New(action.AddLabel, target, WontDoLabel), c), cancel)
	fd.Actions = append(fd.Actions, label, keyed(action.New(action.MarkDone, target, ""), c).WaitFor(label))
}

// keyed is a with the command's key appended to its own: the command's
// write, not one an earlier command made.
func keyed(a action.Action, c event.Command) action.Action {
	a.Key += ":" + c.Key
	return a
}

// waitingFor is a waiting for first, when there is one.
func waitingFor(a action.Action, first *action.Action) action.Action {
	if first == nil {
		return a
	}
	return a.WaitFor(*first)
}
