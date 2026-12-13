package buildqueue

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// startCleanupTimeout is the budget, once a Start returned, of the store
// calls that record or undo it (all sharing one budget) and, separately,
// of the Stop of a Task no row owns: a slow store must not leave that Stop
// no time.
const startCleanupTimeout = 30 * time.Second

// ReasonStartNotRecorded is the reason of a claimed row put back to
// queued because the outcome of its Start could not be stored: the Task,
// if one started, was stopped.
const ReasonStartNotRecorded = "start not recorded"

// start creates the Task of b, a row claimKey marked running, outside
// the store's lock. The row is claimed first, so a crash before the Task
// name is stored leaves a running row Recover marks lost rather than a
// Task no row knows. Once the Task exists, it is recorded on the row, or
// stopped when the row no longer waits for it: cancelled or ended while
// the Task started, or the name could not be stored. A Start error puts a
// row still waiting for its Task back to queued, due after the backoff's
// base delay so a failing runner is not called again on every tick.
//
// When the outcome could not be stored (a store error, or a commit that
// failed), the row is put back to queued with ReasonStartNotRecorded in
// a transaction of its own, once no Task of it runs: the started Task is
// stopped first, and a row whose Task could not be stopped stays running
// for Recover to adopt or fail.
//
// What follows Start runs under its own context, detached from ctx's
// cancellation and bounded by s.cleanupTimeout: the store calls share one
// budget and the orphan Stop has its own; the requeue has one more, of
// startCleanupTimeout, as a store too slow for the first budget may
// still requeue. A shutdown
// that cancels ctx while the Task starts must not leave the Task
// unrecorded and unstopped, nor the key claimed by a start that failed.
func (s *Scheduler) start(ctx context.Context, b store.ImageBuild) error {
	task, startErr := s.runner.Start(ctx, b)
	record, cancel := s.cleanupContext(ctx)
	orphan, err := s.recordStart(record, b, task, startErr)
	cancel()
	if orphan != "" {
		stop, cancel := s.cleanupContext(ctx)
		serr := s.runner.Stop(stop, orphan)
		cancel()
		if serr != nil {
			return errors.Join(err, fmt.Errorf("stop %s: %w", orphan, serr))
		}
	}
	if err != nil {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), startCleanupTimeout)
		defer cancel()
		if rerr := s.release(release, b); rerr != nil {
			err = errors.Join(err, fmt.Errorf("requeue %s: %w", b.ID, rerr))
		}
	}
	return err
}

// release puts b back to queued with ReasonStartNotRecorded when its row
// is still claimed by this start; a row already requeued, recorded,
// cancelled or ended is left alone.
func (s *Scheduler) release(ctx context.Context, b store.ImageBuild) error {
	return s.store.Locked(ctx, func(tx Tx) error {
		cur, err := tx.FindRequest(ctx, b.ID)
		if err != nil {
			return err
		}
		if !claimedBy(cur, b) {
			return nil
		}
		return tx.Update(ctx, s.requeue(cur, ReasonStartNotRecorded))
	})
}

// claimedBy: cur is b's row, still running the attempt b claimed and
// waiting for its Task.
func claimedBy(cur, b store.ImageBuild) bool {
	return cur.ID == b.ID && cur.State == store.BuildRunning &&
		cur.Attempt == b.Attempt && cur.TaskName == ""
}

// requeue returns b queued with reason, due after the backoff's base
// delay.
func (s *Scheduler) requeue(b store.ImageBuild, reason string) store.ImageBuild {
	b.State, b.Reason, b.StartedAt = store.BuildQueued, reason, nil
	b.NotBefore = ptr(s.clock.Now().Add(s.backoff.Base))
	return b
}

// cleanupContext returns a context with ctx's values but not its
// cancellation, done after s.cleanupTimeout.
func (s *Scheduler) cleanupContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), s.cleanupTimeout)
}

// recordStart stores the outcome of b's Start in a locked transaction
// and returns the name of a Task to stop, when no row owns it. When the
// transaction does not commit, nothing was recorded: a started Task is
// returned to stop, and the error joins the outcome's error, if any, and
// the commit's.
func (s *Scheduler) recordStart(ctx context.Context, b store.ImageBuild, task Task, startErr error) (string, error) {
	var orphan string
	var outcome error
	err := s.store.Locked(ctx, func(tx Tx) error {
		orphan, outcome = s.recordStartIn(ctx, tx, b, task, startErr)
		return nil
	})
	if err != nil {
		if startErr == nil {
			orphan = task.Name
		}
		return orphan, errors.Join(outcome, err)
	}
	return orphan, outcome
}

// recordStartIn is recordStart in the locked transaction tx.
func (s *Scheduler) recordStartIn(ctx context.Context, tx Tx, b store.ImageBuild, task Task, startErr error) (string, error) {
	name := task.Name
	cur, err := tx.FindRequest(ctx, b.ID)
	if err != nil {
		if startErr != nil {
			return "", errors.Join(fmt.Errorf("start %s: %w", b.ID, startErr), err)
		}
		return name, err
	}
	claimed := claimedBy(cur, b)
	if startErr != nil {
		return "", s.unclaim(ctx, tx, cur, claimed, startErr)
	}
	if !claimed {
		return name, nil
	}
	cur.TaskName, cur.TaskUID = name, task.UID
	if err := tx.Update(ctx, cur); err != nil {
		return name, err
	}
	return "", nil
}

// unclaim puts a row whose Start failed back to queued, with the error as
// its reason, when it still waits for its Task.
func (s *Scheduler) unclaim(ctx context.Context, tx Tx, cur store.ImageBuild, claimed bool, startErr error) error {
	err := fmt.Errorf("start %s: %w", cur.ID, startErr)
	if !claimed {
		return err
	}
	if uerr := tx.Update(ctx, s.requeue(cur, fmt.Sprintf("start failed: %v", startErr))); uerr != nil {
		return errors.Join(err, uerr)
	}
	return err
}
