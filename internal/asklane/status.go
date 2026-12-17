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
// (store.ActionFailed) is, which leaves it waiting on the owner, as a run's start and end move a do task. Any other task's status is left to its runs.

// askStartStatuses are the statuses an ask makes running: the backlog
// (a task just created, its first message an ask) and waiting on the
// owner (a reply read). A queued task waits for its blockers, and one in
// review or closed is answered as it stands.
var askStartStatuses = []string{route.StatusBacklog, route.StatusWaitingOnYou}

// askAnsweredStatuses are the statuses a recorded reply takes the task
// from: running, so a task moved on since (closed, sent back to the
// backlog) stays where it is.
var askAnsweredStatuses = []string{route.StatusRunning}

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

// answered is the status change recording q's reply makes: an ask task
// waits on the owner; nil for any other task.
func answered(q ask) *route.StatusChange {
	if !q.askTask {
		return nil
	}
	return &route.StatusChange{TaskID: q.spec.Task, Status: route.StatusWaitingOnYou, From: askAnsweredStatuses}
}
