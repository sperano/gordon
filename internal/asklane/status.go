package asklane

import (
	"context"
	"fmt"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// An ask task (store.ModeAsk) has no agent run: its ask is its work. So
// it is running from the first attempt of an ask until the reply of its
// last ask under way is recorded (store.RecordAskReply keeps it running
// while another ask on it is unanswered), or its dead-letter
// (store.ActionFailed) is, which leaves it waiting on the owner, as a
// run's start and end move a do task. Any other task's status is left
// to its runs: a do task in the backlog moved to waiting on the owner
// would read as started, refusing its start. Every recorded answer on an
// open task with no live run notifies the owner (Answered), so the
// owner hears of it and closes the task.

// askStartStatuses are the statuses an ask makes running: the backlog
// (a task just created, its first message an ask) and waiting on the
// owner (a reply read). A queued task waits for its blockers, and one in
// review or closed is answered as it stands.
var askStartStatuses = []string{route.StatusBacklog, route.StatusWaitingOnYou}

// askAnsweredStatuses are the statuses a recorded reply takes an ask
// task from to waiting on the owner: running, its ask under way, and
// the backlog (an ask recorded before its running was).
var askAnsweredStatuses = []string{route.StatusRunning, route.StatusBacklog}

// idleStatuses are the open statuses of a task with no live run, in
// which an answer that leaves the status as it stands notifies the
// owner all the same (store.AskAnswer.Notify). A do task's running is
// a live run, whose end notifies; an ask task's running never stays
// once answered.
var idleStatuses = []store.TaskStatus{store.StatusBacklog, store.StatusQueued, store.StatusWaitingOnYou,
	store.StatusReview, store.StatusReadyToMerge}

// markRunning makes q's task running when it is an ask task in one of
// askStartStatuses. Every attempt writes it again (a no-op once
// running), so an ask that outlives another ask's reply shows running
// again on its next attempt.
func (e *Executor) markRunning(ctx context.Context, q ask) error {
	if !q.askTask {
		return nil
	}
	c := route.StatusChange{TaskID: q.spec.Task, Status: route.StatusRunning, From: askStartStatuses}
	if err := e.Store.ChangeTaskStatus(ctx, c); err != nil {
		return fmt.Errorf("marking task %d running: %w", q.spec.Task, err)
	}
	return nil
}

// answered is what recording q's reply does to its task; nil for a
// chat, whose task's status is not the owner's to act on.
func answered(q ask) *store.AskAnswer {
	if q.global {
		return nil
	}
	a := Answered(q.spec.Task, q.askTask)
	return &a
}

// Answered is what an ask's reply does to task: an ask task (askTask)
// waits on the owner from askAnsweredStatuses, and a task in any mode
// whose status stays in one of idleStatuses notifies the owner.
func Answered(task int64, askTask bool) store.AskAnswer {
	a := store.AskAnswer{Notify: idleStatuses}
	if askTask {
		a.Change = &route.StatusChange{TaskID: task, Status: route.StatusWaitingOnYou, From: askAnsweredStatuses}
	}
	return a
}
