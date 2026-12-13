package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// TaskMoves reads and writes a task row's project (store.Store's
// TaskProject and WithMoveTask): TaskProject says store.ErrNoTaskRow
// for a task without a row, whose project the task sync derives from
// its Vikunja task once it has one. WithMoveTask runs move under the
// task's lock unless a later move-task supersedes the one keyed key, and
// then writes the row's project on the lock's transaction.
type TaskMoves interface {
	TaskProject(ctx context.Context, vikunjaID int64) (string, error)
	WithMoveTask(ctx context.Context, target, key string, vikunjaID int64, project string,
		move func(context.Context) error) (superseded bool, err error)
}

// errNoTaskMoves is a move-task action on an executor without the task
// rows it writes.
var errNoTaskMoves = errors.New("move-task needs the task rows")

// moveTarget is a move-task's task and Vikunja project.
func moveTarget(a action.Action) (task, project int64, err error) {
	if task, err = taskTarget(a); err != nil {
		return 0, 0, err
	}
	project, err = strconv.ParseInt(a.Value, 10, 64)
	if err != nil || project <= 0 || a.Detail == "" {
		return 0, 0, worker.Permanent(fmt.Errorf("move-task needs a Vikunja project id and a project name: %q, %q",
			a.Value, a.Detail))
	}
	return task, project, nil
}

// moveTaskApplied: the Vikunja task is in the action's project, and its
// row says so (or it has none yet).
func (e *Executor) moveTaskApplied(ctx context.Context, a action.Action) (bool, error) {
	id, project, err := moveTarget(a)
	if err != nil {
		return false, err
	}
	if e.TaskMoves == nil {
		return false, worker.Permanent(errNoTaskMoves)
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
// the last command wins whichever action takes the lock first.
func (e *Executor) moveTask(ctx context.Context, a action.Action) error {
	id, _, err := moveTarget(a)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	_, err = e.TaskMoves.WithMoveTask(ctx, string(a.Target), a.Key, id, a.Detail, func(context.Context) error {
		return nil
	})
	return err
}
