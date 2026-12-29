package buildqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/store"
)

// Completed records the end of a running build's Task. A failed
// branch-head build is queued again for the same SHA with attempt+1, due
// once the scheduler's Backoff delay for the failed attempt has passed
// (persisted as its not_before, so it holds across a restart), until its
// image's maxAttempts; the last failure is recorded
// failed with reason retry-exhausted. It is not retried when a newer head
// of its branch is already pending: that row builds instead. A manual
// build is retried the same way, but only when result's FailureClass is
// Transient; any other failure is final. ErrNotRunning when the build is
// not running or result names another Task than the build's.
func (s *Scheduler) Completed(ctx context.Context, buildID string, result Result) error {
	state, ok := finalStates[result.Status]
	if !ok {
		return fmt.Errorf("%w %s: unknown result status %q", ErrInvalidRequest, buildID, result.Status)
	}
	return s.store.Locked(ctx, func(tx Tx) error { return s.completed(ctx, tx, buildID, state, result) })
}

// completed is Completed in the locked transaction tx.
func (s *Scheduler) completed(ctx context.Context, tx Tx, buildID string, state store.BuildState, result Result) error {
	b, err := tx.FindRequest(ctx, buildID)
	if err != nil {
		return err
	}
	if b.ID != buildID || b.State != store.BuildRunning ||
		(result.TaskName != "" && result.TaskName != b.TaskName) {
		return fmt.Errorf("%w: %s (state %s, task %q)", ErrNotRunning, buildID, b.State, b.TaskName)
	}
	switch {
	case state != store.BuildFailed:
	case b.Kind == store.BuildBranchHead:
		return s.failHead(ctx, tx, b, result)
	case b.Kind == store.BuildManual && Transient(result.FailureClass):
		return s.retry(ctx, tx, b, result)
	}
	return tx.Update(ctx, finish(b, state, result.Reason, result.Detail, s.clock.Now()))
}

// failHead fails b, a branch-head build, for good when a newer head of
// its branch is pending, and otherwise retries it.
func (s *Scheduler) failHead(ctx context.Context, tx Tx, b store.ImageBuild, result Result) error {
	active, err := tx.ListActive(ctx)
	if err != nil {
		return err
	}
	if _, newer := pendingHead(active, keyOf(b), b.Branch); newer {
		return tx.Update(ctx, finish(b, store.BuildFailed, result.Reason, result.Detail, s.clock.Now()))
	}
	return s.retry(ctx, tx, b, result)
}

// retry queues failed b again for its next attempt, due after the
// backoff, or fails it with ReasonRetryExhausted at its image's
// maxAttempts.
func (s *Scheduler) retry(ctx context.Context, tx Tx, b store.ImageBuild, result Result) error {
	now := s.clock.Now()
	if b.Attempt >= s.maxAttempts(b) {
		return tx.Update(ctx, finish(b, store.BuildFailed, ReasonRetryExhausted, result.Detail, now))
	}
	retry := b
	retry.State, retry.Attempt = store.BuildQueued, b.Attempt+1
	retry.Reason = fmt.Sprintf("attempt %d failed: %s", b.Attempt, result.Reason)
	retry.StartedAt, retry.TaskName, retry.TaskUID, retry.Result = nil, "", "", nil
	retry.NotBefore = ptr(now.Add(s.backoff.Delay(b.Attempt, result)))
	return tx.Update(ctx, retry)
}

// maxAttempts is the image's onPush maxAttempts, for a manual build too;
// the catalogue default of the build's artifact
// (buildcatalog.DefaultMaxAttemptsOf) when the image has left the
// catalogue or has no push automation.
func (s *Scheduler) maxAttempts(b store.ImageBuild) int {
	img, err := s.catalog.Lookup(b.Image, b.Environment)
	if err != nil || img.OnPush == nil {
		return buildcatalog.DefaultMaxAttemptsOf(b.Artifact)
	}
	return img.OnPush.MaxAttempts
}

// Recover reconciles the running rows with the Tasks found at start-up: a
// row whose Task is in existing keeps running (adopting the Task's name
// when the row has none: a crash between Start and storing it; and its UID
// when the row's differs: a Task an earlier release started or retried,
// which stores none), any other
// is failed with reason "task lost". Queued and waiting rows are left
// alone; the next tick starts them.
func (s *Scheduler) Recover(ctx context.Context, existing []TaskRef) error {
	now := s.clock.Now()
	var errs []error
	err := s.store.Locked(ctx, func(tx Tx) error {
		active, err := tx.ListActive(ctx)
		if err != nil {
			return err
		}
		for _, b := range active {
			if b.State != store.BuildRunning {
				continue
			}
			if err := recoverOne(ctx, tx, b, existing, now); err != nil {
				errs = append(errs, err)
			}
		}
		return nil
	})
	return errors.Join(append(errs, err)...)
}

func recoverOne(ctx context.Context, tx Tx, b store.ImageBuild, existing []TaskRef, now time.Time) error {
	i := slices.IndexFunc(existing, func(t TaskRef) bool {
		return t.BuildID == b.ID && (b.TaskName == "" || t.TaskName == b.TaskName)
	})
	switch {
	case i < 0:
		return tx.Update(ctx, finish(b, store.BuildFailed, ReasonTaskLost, b.Result, now))
	case b.TaskName == "" || (existing[i].TaskUID != "" && existing[i].TaskUID != b.TaskUID):
		b.TaskName, b.TaskUID = existing[i].TaskName, existing[i].TaskUID
		return tx.Update(ctx, b)
	}
	return nil
}

// finish moves b to a final state at now.
func finish(b store.ImageBuild, state store.BuildState, reason string, result json.RawMessage, now time.Time) store.ImageBuild {
	b.State, b.Reason, b.Result, b.FinishedAt = state, reason, result, ptr(now)
	return b
}
