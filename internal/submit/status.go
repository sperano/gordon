package submit

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// RunStatusStore writes a run's status change (store.Store.ChangeRunStatus).
type RunStatusStore interface {
	ChangeRunStatus(ctx context.Context, inboxID int64, c route.StatusChange) error
}

// RunStatus is the observer's hook that moves a task's status once its
// run finished: a run of the task (its agent run or a follow-up) that
// ended leaves the task waiting on the owner, or in review while its
// agent pull request is open (a follow-up asked for a change on it).
// A successful alert triage run completes its internal batch task.
// A limit stop queues the task until its restart; waiting for subtasks (a
// pending wake and no proposal waiting for the owner's go)
// leaves it running until the wake starts its next run. Only a queued or running task
// moves: one in review, done or moved on since stays.
type RunStatus struct {
	Store RunStatusStore
}

// Finished moves the run's task's status; any other run moves none.
func (s *RunStatus) Finished(ctx context.Context, r store.ObservedRun, t kelos.Task) error {
	if r.TaskID <= 0 || !slices.Contains(run.TaskFamilies, r.Family) {
		return nil
	}
	c := route.StatusChange{TaskID: r.TaskID, Status: route.StatusWaitingOnYou,
		From: []string{route.StatusQueued, route.StatusRunning}, UnlessWaking: true, ReviewIfPROpen: true}
	if r.Family == run.AlertTriage && t.Status != nil && t.Status.Phase == kelos.PhaseSucceeded {
		c = route.StatusChange{TaskID: r.TaskID, Status: route.StatusDone,
			From: []string{route.StatusQueued, route.StatusRunning}}
	}
	if t.LimitStop() {
		c = route.StatusChange{TaskID: r.TaskID, Status: route.StatusQueued, From: []string{route.StatusRunning}}
	}
	return s.Store.ChangeRunStatus(ctx, r.InboxID, c)
}
