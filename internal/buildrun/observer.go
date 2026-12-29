package buildrun

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildtask"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
)

// StartGrace is how long a running build may have no Task name and no
// queued creation (its start between the claim and the creation's
// queueing) before the Observer fails it as lost: a worker that died
// there left it so.
const StartGrace = 2 * time.Minute

// ObservedBuilds reads the builds the Observer follows.
type ObservedBuilds interface {
	ListActive(ctx context.Context) ([]store.ImageBuild, error)
	Get(ctx context.Context, id string) (store.ImageBuild, error)
}

// ActionStates reads the states of image build actions by key.
type ActionStates interface {
	ImageBuildActionStates(ctx context.Context, keys []string) (map[string]string, error)
}

// TaskLister lists Tasks by label selector.
type TaskLister interface {
	List(ctx context.Context, selector string) ([]kelos.Task, error)
}

// Completer is the part of the scheduler the Observer reports to.
type Completer interface {
	Completed(ctx context.Context, buildID string, result buildqueue.Result) error
}

// Stopper queues a Task's deletion (Runner.Stop).
type Stopper interface {
	Stop(ctx context.Context, b store.ImageBuild, taskName string) error
}

// Observer follows the running builds through the Tasks carrying
// buildtask.LabelBuild: a Task that ended reports its parsed result, one
// running past its creation plus its artifact's template's deadline plus
// buildtask.TaskGrace fails its build (buildtask.ReasonDeadline) and is
// deleted, and a running build whose Task is gone while its creation is
// settled (done, dead-lettered, cancelled) fails as lost
// (buildqueue.ReasonTaskLost). A Task still running for no running build
// (its build cancelled while the Task was being created) is deleted.
type Observer struct {
	Builds    ObservedBuilds
	Actions   ActionStates
	Kelos     TaskLister
	Completer Completer
	Runner    Runner
	// Deadlines are each artifact's template's activeDeadlineSeconds
	// (buildtask.Templates.Deadlines).
	Deadlines map[store.BuildArtifact]time.Duration
	Now       func() time.Time
	Log       *slog.Logger
}

// observed is a running build and what the Observer read of it.
type observed struct {
	build store.ImageBuild
	// name is the build's Task: the recorded one, else the one its start
	// is creating.
	name string
	// create is its creation's state, "" when none is queued.
	create string
}

// Once observes every running build and every build Task once; the
// errors of the builds it could not record are returned joined.
func (o *Observer) Once(ctx context.Context) error {
	running, err := o.running(ctx)
	if err != nil {
		return err
	}
	// The creations are read before the Tasks: a creation done after
	// this read is read as unsettled, so a Task created after the list
	// is never taken for a lost one.
	if err := o.readCreations(ctx, running); err != nil {
		return err
	}
	tasks, err := o.Kelos.List(ctx, buildtask.LabelBuild)
	if err != nil {
		return fmt.Errorf("list build tasks: %w", err)
	}
	// A build's Task is the one of its name, and only if it carries the
	// build's labels: another Task with the same labels is not taken for
	// it, whatever the list's order.
	byName := make(map[string]kelos.Task, len(tasks))
	for _, t := range tasks {
		byName[t.Metadata.Name] = t
	}
	var errs []error
	followed := map[buildtask.Owner]bool{}
	for _, r := range running {
		owner := buildtask.Owner{BuildID: r.build.ID, Attempt: attempt(r.build)}
		followed[owner] = true
		t, found := byName[r.name]
		if found {
			got, ok := buildtask.OwnerOf(t)
			found = ok && got == owner
		}
		if err := o.observe(ctx, r, t, found); err != nil {
			errs = append(errs, fmt.Errorf("build %s: %w", r.build.ID, err))
		}
	}
	for _, t := range tasks {
		if owner, ok := buildtask.OwnerOf(t); ok && !followed[owner] && !t.Finished() {
			if err := o.orphan(ctx, owner, t); err != nil {
				errs = append(errs, fmt.Errorf("task %s: %w", t.Metadata.Name, err))
			}
		}
	}
	return errors.Join(errs...)
}

// running reads the running builds and their Task names.
func (o *Observer) running(ctx context.Context) ([]observed, error) {
	active, err := o.Builds.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list builds: %w", err)
	}
	var out []observed
	for _, b := range active {
		if b.State != store.BuildRunning {
			continue
		}
		name := b.TaskName
		if name == "" {
			if name, err = buildtask.TaskName(b); err != nil {
				return nil, err
			}
		}
		out = append(out, observed{build: b, name: name})
	}
	return out, nil
}

// readCreations sets each running build's creation state.
func (o *Observer) readCreations(ctx context.Context, running []observed) error {
	if len(running) == 0 {
		return nil
	}
	keys := make([]string, len(running))
	for i, r := range running {
		keys[i] = o.Runner.Create(r.build, r.name).Key
	}
	states, err := o.Actions.ImageBuildActionStates(ctx, keys)
	if err != nil {
		return fmt.Errorf("read build task creations: %w", err)
	}
	for i := range running {
		running[i].create = states[keys[i]]
	}
	return nil
}

// observe records what became of r's Task t (found false: there is
// none).
func (o *Observer) observe(ctx context.Context, r observed, t kelos.Task, found bool) error {
	b := r.build
	switch {
	case !found && o.creating(r):
		return nil
	case !found:
		return o.complete(ctx, b, buildqueue.Result{Status: buildqueue.StatusFailed, TaskName: b.TaskName,
			Reason: buildqueue.ReasonTaskLost})
	case t.Finished():
		result := buildtask.ParseResult(t)
		result.TaskName = b.TaskName
		return o.complete(ctx, b, result)
	case !o.pastDeadline(t, b):
		return nil
	}
	err := o.complete(ctx, b, buildqueue.Result{Status: buildqueue.StatusFailed, TaskName: b.TaskName,
		Reason: buildtask.ReasonDeadline})
	if err != nil {
		return err
	}
	return o.Runner.Stop(ctx, b, r.name)
}

// creating reports a build whose Task may still come: its creation
// queued and not settled, or, with no Task name recorded and no creation
// queued yet, a start under way for less than StartGrace.
func (o *Observer) creating(r observed) bool {
	switch r.create {
	case store.ActionPending, store.ActionRunning, store.ActionAmbiguous:
		return true
	case "":
		started := r.build.StartedAt
		return r.build.TaskName == "" && started != nil && o.Now().Sub(*started) < StartGrace
	}
	return false
}

// pastDeadline reports b's Task t created more than b's artifact's
// deadline plus buildtask.TaskGrace ago; one without a readable creation
// time, or of an artifact with no deadline (its template since removed),
// never is.
func (o *Observer) pastDeadline(t kelos.Task, b store.ImageBuild) bool {
	a := b.Artifact
	if a == "" {
		a = store.BuildArtifactImage
	}
	deadline, ok := o.Deadlines[a]
	created, err := time.Parse(time.RFC3339, t.Metadata.CreationTimestamp)
	return ok && err == nil && o.Now().Sub(created) > deadline+buildtask.TaskGrace
}

// complete reports result for b; a build no longer running that Task
// (cancelled, retried, reported by another worker) is not an error.
func (o *Observer) complete(ctx context.Context, b store.ImageBuild, result buildqueue.Result) error {
	err := o.Completer.Completed(ctx, b.ID, result)
	if errors.Is(err, buildqueue.ErrNotRunning) {
		return nil
	}
	if err == nil {
		o.Log.Info("image build ended", "build", b.ID, "attempt", attempt(b), "status", string(result.Status),
			"reason", result.Reason)
	}
	return err
}

// orphan deletes t, a Task still running for owner, when owner's build
// is not active at that attempt when read again (the list may hold a
// Task created for a build claimed after the builds were read).
func (o *Observer) orphan(ctx context.Context, owner buildtask.Owner, t kelos.Task) error {
	b, err := o.Builds.Get(ctx, owner.BuildID)
	switch {
	case errors.Is(err, store.ErrBuildNotFound):
		b = store.ImageBuild{ID: owner.BuildID, Attempt: owner.Attempt}
	case err != nil:
		return err
	case active(b, owner):
		return nil
	}
	b.Attempt = owner.Attempt
	return o.Runner.Stop(ctx, b, t.Metadata.Name)
}
