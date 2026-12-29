package buildrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildtask"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// Builds reads a build row.
type Builds interface {
	Get(ctx context.Context, id string) (store.ImageBuild, error)
}

// TaskAPI is the part of the Kelos client the executors use.
type TaskAPI interface {
	CreateObject(ctx context.Context, obj map[string]any) (kelos.Task, error)
	Get(ctx context.Context, name string) (kelos.Task, json.RawMessage, error)
	Delete(ctx context.Context, name, uid string) error
}

// Errors a build task action is deferred with: the build is not done
// with the attempt yet.
var (
	errQueuedAgain = errors.New("the build is queued again for this attempt: its Task waits for the next start")
	errStillRuns   = errors.New("the build still runs this attempt: its Task is deleted once it moved on")
)

// Creator creates a build attempt's Task (action.CreateBuildTask) from
// its artifact's template, while the build runs that attempt. A Task of that name
// already there is adopted only when its labels name the same build and
// attempt.
type Creator struct {
	Builds    Builds
	Kelos     TaskAPI
	Templates buildtask.Templates
	// Delay is how long a creation waits when the build was put back to
	// queued for the attempt (its start not recorded), before it is tried
	// again: the scheduler's tick interval.
	Delay time.Duration
}

// Execute creates the Task.
func (c Creator) Execute(ctx context.Context, a action.Action) error {
	ref, err := parseAction(a, action.CreateBuildTask)
	if err != nil {
		return outcome.Permanent(err)
	}
	b, err := c.Builds.Get(ctx, ref.BuildID)
	switch {
	case errors.Is(err, store.ErrBuildNotFound):
		return outcome.Cancelled(fmt.Sprintf("build %s is gone", ref.BuildID))
	case err != nil:
		return err
	case !active(b, ref.Owner):
		return outcome.Cancelled(fmt.Sprintf("build %s no longer runs attempt %d (%s, attempt %d)", b.ID, ref.Attempt,
			b.State, attempt(b)))
	case b.State != store.BuildRunning:
		return outcome.Deferred(errQueuedAgain, "", c.Delay)
	}
	tmpl, err := c.Templates.For(b.Artifact)
	if err != nil {
		return outcome.Permanent(err)
	}
	obj, name, err := tmpl.Render(b)
	if err != nil {
		return outcome.Permanent(err)
	}
	if name != ref.name {
		return outcome.Permanent(fmt.Errorf("build %s attempt %d renders Task %s, not %s", b.ID, ref.Attempt, name, ref.name))
	}
	_, err = c.Kelos.CreateObject(ctx, obj)
	if kelos.IsAlreadyExists(err) {
		return c.adopt(ctx, ref)
	}
	return writeError(err)
}

// adopt accepts the Task already named like ref's when its labels are
// ref's build and attempt.
func (c Creator) adopt(ctx context.Context, ref taskRef) error {
	t, _, err := c.Kelos.Get(ctx, ref.name)
	switch {
	case kelos.IsNotFound(err):
		// Deleted since the create: the next attempt creates it again.
		return fmt.Errorf("task %s existed, then was gone: %w", ref.name, err)
	case err != nil:
		return readError(fmt.Errorf("task %s exists, reading it: %w", ref.name, err))
	}
	if !ref.Owns(t) {
		return outcome.Permanent(fmt.Errorf("task %s exists for build %q attempt %q, not %q attempt %d", ref.name,
			t.Metadata.Labels[buildtask.LabelBuild], t.Metadata.Labels[buildtask.LabelAttempt], ref.BuildID, ref.Attempt))
	}
	return nil
}

// Recover reports the creation applied when the Task of that name is
// there with the build's and attempt's labels; a Task of another build
// is not this write's, which Execute then refuses.
func (c Creator) Recover(ctx context.Context, a action.Action) (bool, error) {
	ref, err := parseAction(a, action.CreateBuildTask)
	if err != nil {
		return false, outcome.Permanent(err)
	}
	t, _, err := c.Kelos.Get(ctx, ref.name)
	switch {
	case kelos.IsNotFound(err):
		return false, nil
	case err != nil:
		return false, err
	}
	return ref.Owns(t), nil
}

// Deleter deletes a build attempt's Task (action.DeleteBuildTask) once
// the build no longer runs that attempt: cancelled, ended, retried, or
// gone. A Task whose labels are another build's or attempt's is never
// deleted, nor a Task recreated under the name since it was read.
type Deleter struct {
	Builds Builds
	Kelos  TaskAPI
	// Delay is how long a deletion waits while the build still runs the
	// attempt (a cancel not yet recorded): the scheduler's tick interval.
	Delay time.Duration
}

// Execute deletes the Task; one already gone is success.
func (d Deleter) Execute(ctx context.Context, a action.Action) error {
	ref, err := parseAction(a, action.DeleteBuildTask)
	if err != nil {
		return outcome.Permanent(err)
	}
	b, err := d.Builds.Get(ctx, ref.BuildID)
	switch {
	case errors.Is(err, store.ErrBuildNotFound):
	case err != nil:
		return err
	case active(b, ref.Owner):
		return outcome.Deferred(errStillRuns, "", d.Delay)
	}
	t, _, err := d.Kelos.Get(ctx, ref.name)
	switch {
	case kelos.IsNotFound(err):
		return nil
	case err != nil:
		return readError(err)
	case !ref.Owns(t):
		return outcome.Permanent(fmt.Errorf("task %s is not build %s attempt %d's", ref.name, ref.BuildID, ref.Attempt))
	}
	err = d.Kelos.Delete(ctx, ref.name, t.Metadata.UID)
	if kelos.IsConflict(err) {
		// Recreated under the name since the read: never delete it blind.
		return fmt.Errorf("task %s changed while deleting it: %w", ref.name, err)
	}
	return writeError(err)
}

// Recover reports the deletion applied once no Task has the name.
func (d Deleter) Recover(ctx context.Context, a action.Action) (bool, error) {
	ref, err := parseAction(a, action.DeleteBuildTask)
	if err != nil {
		return false, outcome.Permanent(err)
	}
	_, _, err = d.Kelos.Get(ctx, ref.name)
	switch {
	case kelos.IsNotFound(err):
		return true, nil
	case err != nil:
		return false, err
	}
	return false, nil
}

// writeError classifies a create's or delete's error for the outbox: a
// write that may have applied is ambiguous, one the API server refused
// as such permanent.
func writeError(err error) error {
	switch {
	case err == nil:
		return nil
	case kelos.IsAmbiguous(err):
		return outcome.Ambiguous(err)
	case kelos.IsRefused(err):
		return outcome.Permanent(err)
	}
	return err
}

// readError classifies a read's error: a refused read is permanent,
// any other retried (a read applies nothing).
func readError(err error) error {
	if kelos.IsRefused(err) {
		return outcome.Permanent(err)
	}
	return err
}
