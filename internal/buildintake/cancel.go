package buildintake

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// Canceller is the part of the scheduler a cancel uses:
// *buildqueue.Scheduler.
type Canceller interface {
	CancelBy(ctx context.Context, id, by string) (store.ImageBuild, error)
	Get(ctx context.Context, id string) (store.ImageBuild, error)
}

// CancelExecutor performs action.CancelImageBuild, the owner's
// cancel-build: it cancels the build Value as Detail. A build finished
// (or gone) meanwhile has nothing left to cancel, so the action is made:
// a retry after an ambiguous cancel finds the build cancelled.
type CancelExecutor struct {
	Queue Canceller
}

// errNotCancel refuses an action of another kind, or one without a
// valid build id.
var errNotCancel = errors.New("not a cancel-image-build action of a build id")

// Execute cancels the build; a store or Task-stop error is retried.
func (e CancelExecutor) Execute(ctx context.Context, a action.Action) error {
	if err := checkCancel(a); err != nil {
		return err
	}
	_, err := e.Queue.CancelBy(ctx, a.Value, a.Detail)
	if err == nil || errors.Is(err, buildqueue.ErrNotCancellable) || errors.Is(err, store.ErrBuildNotFound) {
		return nil
	}
	return fmt.Errorf("cancelling image build %s: %w", a.Value, err)
}

// Recover reports the cancel made once the build is finished or gone:
// an active one is cancelled again.
func (e CancelExecutor) Recover(ctx context.Context, a action.Action) (bool, error) {
	if err := checkCancel(a); err != nil {
		return false, err
	}
	b, err := e.Queue.Get(ctx, a.Value)
	switch {
	case errors.Is(err, store.ErrBuildNotFound):
		return true, nil
	case err != nil:
		return false, err
	}
	return b.State.Finished(), nil
}

// checkCancel refuses for good an action Execute cannot make.
func checkCancel(a action.Action) error {
	if a.Kind != action.CancelImageBuild || !store.ValidBuildID(a.Value) {
		return outcome.Permanent(fmt.Errorf("%w: %s %q", errNotCancel, a.Kind, a.Value))
	}
	return nil
}
