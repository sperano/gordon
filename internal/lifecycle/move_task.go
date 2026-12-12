package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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

// moveTask moves the Vikunja task holding the task's lock, then has the
// row's project written: once Vikunja says so, so the task sync, which
// reads the project from the Vikunja task, never moves it back. An
// action a later move-task of the task supersedes changes nothing, so
// the last command wins whichever action takes the lock first.
func (e *Executor) moveTask(ctx context.Context, a action.Action) error {
	id, project, err := moveTarget(a)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	_, err = e.TaskMoves.WithMoveTask(ctx, string(a.Target), a.Key, id, a.Detail, func(ctx context.Context) error {
		if only, err := e.gordonOnly(ctx, id); err != nil || only {
			// The row write after it is all a Gordon-only task's move is.
			return err
		}
		return e.W.MoveTask(ctx, id, project)
	})
	return err
}

// MoveTask moves a task to another project: Vikunja's update replaces
// the task, so the task as read now is sent back with its project
// changed, without its bucket (one of the old project's views), so that
// Vikunja puts it in the new project's default bucket. A task already
// there is left as it is.
func (w *Writer) MoveTask(ctx context.Context, task, project int64) error {
	var raw map[string]any
	if err := w.get(ctx, fmt.Sprintf("/tasks/%d", task), nil, &raw); err != nil {
		return err
	}
	if id, ok := raw["project_id"].(float64); ok && int64(id) == project {
		return nil
	}
	raw["project_id"] = project
	delete(raw, "bucket_id")
	return w.do(ctx, http.MethodPost, fmt.Sprintf("/tasks/%d", task), nil, raw, nil)
}
