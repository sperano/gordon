package buildqueue

import (
	"context"
	"fmt"

	"github.com/sperano/gordon/internal/store"
)

// Cancel stops a build: a queued or waiting one is cancelled at once, a
// running one has its Task stopped first (a Stop error leaves it running).
// A running build whose Task is still starting is cancelled at once; the
// start stops the Task when it finds the row cancelled. Either way the
// row no longer holds its key; with WithLiveTasks, its Task holds the key
// and a slot until it ended or is gone. ErrNotCancellable for a finished build,
// store.ErrBuildNotFound for an unknown id.
//
// Stop runs outside the store's lock. When the build moved on meanwhile, Cancel
// answers for the row as it is then: ErrNotCancellable once it finished,
// and a cancel of its next attempt when it was retried.
func (s *Scheduler) Cancel(ctx context.Context, id string) (store.ImageBuild, error) {
	return s.CancelBy(ctx, id, "")
}

// CancelBy is Cancel recording who cancelled (cancelled_by); by may be
// empty.
func (s *Scheduler) CancelBy(ctx context.Context, id, by string) (store.ImageBuild, error) {
	b, stop, err := s.cancelNow(ctx, id, by)
	if err != nil || !stop {
		return b, err
	}
	if err := s.runner.Stop(ctx, b, b.TaskName); err != nil {
		return store.ImageBuild{}, fmt.Errorf("stop %s: %w", b.TaskName, err)
	}
	return s.cancelStopped(ctx, id, by, b)
}

// cancelNow cancels a build that has no Task to stop, or returns it with
// stop set when its Task must be stopped first.
func (s *Scheduler) cancelNow(ctx context.Context, id, by string) (store.ImageBuild, bool, error) {
	var stop bool
	b, err := locked(ctx, s.store, func(tx Tx) (store.ImageBuild, error) {
		b, err := tx.FindRequest(ctx, id)
		if err != nil {
			return store.ImageBuild{}, err
		}
		if b.State.Finished() {
			return store.ImageBuild{}, fmt.Errorf("%w: %s is %s", ErrNotCancellable, b.ID, b.State)
		}
		if b.State == store.BuildRunning && b.TaskName != "" {
			stop = true
			return b, nil
		}
		return s.cancelled(ctx, tx, b, by)
	})
	return b, stop && err == nil, err
}

// cancelStopped records the cancel of stopped, whose Task Stop deleted,
// when the row still runs that Task; otherwise it cancels the row as it is
// now.
func (s *Scheduler) cancelStopped(ctx context.Context, id, by string, stopped store.ImageBuild) (store.ImageBuild, error) {
	var again bool
	b, err := locked(ctx, s.store, func(tx Tx) (store.ImageBuild, error) {
		cur, err := tx.FindRequest(ctx, id)
		if err != nil {
			return store.ImageBuild{}, err
		}
		if cur.State == store.BuildRunning && cur.TaskName == stopped.TaskName {
			return s.cancelled(ctx, tx, cur, by)
		}
		again = true
		return store.ImageBuild{}, nil
	})
	if err != nil || !again {
		return b, err
	}
	return s.CancelBy(ctx, id, by)
}

func (s *Scheduler) cancelled(ctx context.Context, tx Tx, b store.ImageBuild, by string) (store.ImageBuild, error) {
	b = finish(b, store.BuildCancelled, ReasonCancelled, b.Result, s.clock.Now())
	b.CancelledBy = by
	if err := tx.Update(ctx, b); err != nil {
		return store.ImageBuild{}, err
	}
	return b, nil
}
