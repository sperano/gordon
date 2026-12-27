package asklane

import (
	"context"
	"fmt"

	"github.com/sperano/gordon/internal/route"
)

// An ask task (store.ModeAsk) has no agent run: its ask is its work. So
// it is running from the first attempt of an ask until the reply of its
// last ask under way is recorded (store.RecordAskReply keeps it running
// while another ask on it is unanswered), or its dead-letter
// (store.ActionFailed) is, which leaves it waiting on the owner, as a
// run's start and end move a do task. A recorded reply leaves a task in
// any mode waiting on the owner when no run of it is live (answered), so
// the owner is notified of every answer and closes the task.

// askStartStatuses are the statuses an ask makes running: the backlog
// (a task just created, its first message an ask) and waiting on the
// owner (a reply read). A queued task waits for its blockers, and one in
// review or closed is answered as it stands.
var askStartStatuses = []string{route.StatusBacklog, route.StatusWaitingOnYou}

// askAnsweredStatuses are the statuses a recorded reply takes a task
// from to waiting on the owner: the backlog, and waiting on the owner
// (written again, a no-op). A queued task waits for its blockers or its
// restart, a running one has a live run, and one in review, ready to
// merge or closed is left as it stands.
var askAnsweredStatuses = []string{route.StatusBacklog, route.StatusWaitingOnYou}

// askTaskAnsweredStatuses are askAnsweredStatuses and running, for an
// ask task: running is its ask under way, not a run.
var askTaskAnsweredStatuses = append([]string{route.StatusRunning}, askAnsweredStatuses...)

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

// answered is the status change recording q's reply makes; nil for a
// chat, whose task's status is not the owner's to act on.
func answered(q ask) *route.StatusChange {
	if q.global {
		return nil
	}
	c := Answered(q.spec.Task, q.askTask)
	return &c
}

// Answered is the status change an ask's reply on task makes: waiting on
// the owner from askAnsweredStatuses, and also from running when task is
// an ask task (askTask).
func Answered(task int64, askTask bool) route.StatusChange {
	from := askAnsweredStatuses
	if askTask {
		from = askTaskAnsweredStatuses
	}
	return route.StatusChange{TaskID: task, Status: route.StatusWaitingOnYou, From: from}
}
