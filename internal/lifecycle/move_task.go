package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// TaskMoves reads and writes a task row's project (store.Store's
// TaskProject, LiveTaskRuns and WithMoveTask): TaskProject says store.ErrNoTaskRow
// for a task without a row, which has no project in Gordon. LiveTaskRuns
// names the task's runs (implementation, follow-up, wake and alert
// triage: run.TaskFamilies) not finished yet. WithMoveTask runs move under the
// task's lock unless a later move-task supersedes the one keyed key, and
// then writes the row's project on the lock's transaction.
type TaskMoves interface {
	TaskProject(ctx context.Context, taskID int64) (string, error)
	LiveTaskRuns(ctx context.Context, taskID int64) ([]string, error)
	WithMoveTask(ctx context.Context, target, key string, taskID int64, project string,
		move func(context.Context) error) (superseded bool, err error)
}

var (
	// errNoTaskMoves is a move-task action on an executor without the
	// task rows it writes.
	errNoTaskMoves = errors.New("move-task needs the task rows")
	// errMoveRunLive holds a move-task while a run of its task is live.
	errMoveRunLive = errors.New("a run of the task is live")
)

// moveCancelledInReview is why a move-task is cancelled once its task
// is in review or ready to merge: its pull request belongs to the old
// project's repository.
const moveCancelledInReview = "the task's pull request is open"

// moveTarget is a move-task's task and project id.
func moveTarget(a action.Action) (task, project int64, err error) {
	if task, err = taskTarget(a); err != nil {
		return 0, 0, err
	}
	project, err = strconv.ParseInt(a.Value, 10, 64)
	if err != nil || project <= 0 || a.Detail == "" {
		return 0, 0, outcome.Permanent(fmt.Errorf("move-task needs a project id and a project name: %q, %q",
			a.Value, a.Detail))
	}
	return task, project, nil
}

// moveTaskApplied: the task is in the action's project, and its
// row says so (or it has none yet).
func (e *Executor) moveTaskApplied(ctx context.Context, a action.Action) (bool, error) {
	id, project, err := moveTarget(a)
	if err != nil {
		return false, err
	}
	if e.TaskMoves == nil {
		return false, outcome.Permanent(errNoTaskMoves)
	}
	t, err := e.task(ctx, id)
	if err != nil || t.ProjectID != project {
		return false, err
	}
	name, err := e.TaskMoves.TaskProject(ctx, id)
	if errors.Is(err, store.ErrNoTaskRow) {
		return true, nil
	}
	return name == a.Detail, err
}

// moveTask has the row's project written holding the task's lock. An
// action a later move-task of the task supersedes changes nothing, so
// the last command wins whichever action takes the lock first. It waits
// as moveHold says.
func (e *Executor) moveTask(ctx context.Context, a action.Action) error {
	id, _, err := moveTarget(a)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	_, err = e.TaskMoves.WithMoveTask(ctx, string(a.Target), a.Key, id, a.Detail, func(ctx context.Context) error {
		return e.moveHold(ctx, id)
	})
	return err
}

// moveHold is nil when task id may move now. While a run of the task is
// live (the run of the agent that moves its own misfiled task)
// the move is deferred, without counting an attempt, until the run
// ended: the run works in the old project's Workspace. Once the task is
// in review or ready to merge (a pull request the run opened meanwhile,
// in the old project's repository), the move is cancelled.
func (e *Executor) moveHold(ctx context.Context, id int64) error {
	live, err := e.TaskMoves.LiveTaskRuns(ctx, id)
	if err != nil {
		return fmt.Errorf("reading the task's live runs: %w", err)
	}
	if len(live) > 0 {
		return outcome.Deferred(fmt.Errorf("%w: %s", errMoveRunLive, strings.Join(live, ", ")), "", 0)
	}
	status, err := e.rowStatus(ctx, id)
	if err != nil {
		return err
	}
	if status == store.StatusReview || status == store.StatusReadyToMerge {
		return outcome.Cancelled(moveCancelledInReview)
	}
	return nil
}
