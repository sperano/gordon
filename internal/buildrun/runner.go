// Package buildrun runs image builds as Kelos Tasks through the outbox:
// the scheduler's Runner queues a build attempt's Task creation and
// deletion as actions, the executors make them, and the Observer reports
// each Task's end to the scheduler from the worker's Task reads. Every
// write to Kubernetes goes through the outbox (create-build-task,
// delete-build-task), keyed by the build and its attempt.
package buildrun

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildtask"
	"github.com/sperano/gordon/internal/store"
)

// Queue is the part of the store the Runner queues actions with.
type Queue interface {
	QueueImageBuildActions(ctx context.Context, actions ...action.Action) error
}

// Runner is the scheduler's buildqueue.Runner: Start and Stop queue the
// actions that create and delete a build attempt's Task in Namespace.
// Start returns the Task's name before the Task exists; the Observer
// tells its end, or its loss.
type Runner struct {
	Queue     Queue
	Namespace string
	// Templates are the Creator's: Start refuses a build whose artifact
	// has none, so the scheduler leaves it queued with that reason.
	Templates buildtask.Templates
}

// Start queues the creation of b's Task and returns its name (no UID:
// the Task is not created yet); buildtask.ErrNoTemplate when b's
// artifact has no template.
func (r Runner) Start(ctx context.Context, b store.ImageBuild) (buildqueue.Task, error) {
	if _, err := r.Templates.For(b.Artifact); err != nil {
		return buildqueue.Task{}, err
	}
	name, err := buildtask.TaskName(b)
	if err != nil {
		return buildqueue.Task{}, err
	}
	if err := r.Queue.QueueImageBuildActions(ctx, r.Create(b, name)); err != nil {
		return buildqueue.Task{}, fmt.Errorf("queue the creation of %s: %w", name, err)
	}
	return buildqueue.Task{Name: name}, nil
}

// Stop queues the deletion of taskName, the Task of b's attempt, once its
// creation is settled (a cancelled or dead-lettered creation cancels it).
func (r Runner) Stop(ctx context.Context, b store.ImageBuild, taskName string) error {
	del := action.BuildTask(action.DeleteBuildTask, r.Namespace, taskName, b.ID, attempt(b)).WaitFor(r.Create(b, taskName))
	if err := r.Queue.QueueImageBuildActions(ctx, del); err != nil {
		return fmt.Errorf("queue the deletion of %s: %w", taskName, err)
	}
	return nil
}

// Create is the create-build-task action of taskName, b's attempt's
// Task.
func (r Runner) Create(b store.ImageBuild, taskName string) action.Action {
	return action.BuildTask(action.CreateBuildTask, r.Namespace, taskName, b.ID, attempt(b))
}

// attempt is b's attempt, 1 below it as the store counts.
func attempt(b store.ImageBuild) int { return max(b.Attempt, 1) }

// taskRef is what a build task action names: the Task and the build
// attempt it is for.
type taskRef struct {
	buildtask.Owner
	name string
}

// parseAction reads a create-build-task or delete-build-task action of
// kind: target kelos/<namespace>/<name>, Value the build id, Detail the
// attempt.
func parseAction(a action.Action, kind action.Kind) (taskRef, error) {
	rest, ok := strings.CutPrefix(string(a.Target), "kelos/")
	ns, name, cut := strings.Cut(rest, "/")
	n, err := strconv.Atoi(a.Detail)
	if a.Kind != kind || !ok || !cut || ns == "" || name == "" || strings.Contains(name, "/") || a.Value == "" ||
		err != nil || n < 1 {
		return taskRef{}, fmt.Errorf("malformed %s action %q", kind, a.Key)
	}
	return taskRef{Owner: buildtask.Owner{BuildID: a.Value, Attempt: n}, name: name}, nil
}

// active reports a build still queued, waiting or running the attempt
// ref names: its Task is, or will again be, its own.
func active(b store.ImageBuild, ref buildtask.Owner) bool {
	return b.ID == ref.BuildID && attempt(b) == ref.Attempt && !b.State.Finished()
}
