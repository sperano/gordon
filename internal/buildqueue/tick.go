package buildqueue

import (
	"context"
	"errors"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// Tick starts what can start at now: for every key with no running build
// and no live Task of an earlier one (WithLiveTasks),
// the first of its due rows, in created_at order, that is ready, while
// fewer than the scheduler's maxRunning builds run in all (WithMaxRunning);
// the keys are visited by their oldest pending row, so the longest waiting
// key takes a free slot first. With no slot free, Tick reads no check runs
// and claims nothing, even when a build ends before its claim: the next
// tick, which reads the checks, fills that slot. A due
// branch-head row whose required checks have not all passed is marked
// waiting with the reason and skipped, so it does not hold back the rows
// behind it; it is checked again on the next tick. A Start error leaves the
// row queued with the error as its reason, due again after the backoff's
// base delay, and ends the key's turn until the next tick. Errors of one key do not stop the others; they are
// returned joined.
//
// Tick first retries the requeues earlier starts could not write (see
// start), whether or not it holds the lease, so a row left running with
// no Task frees its key and slot without waiting for a restart. It then
// takes (or renews) the scheduler's worker lease and does
// nothing while another worker holds it. Holding it, Tick stops there
// when no pending row is due or the running rows fill every slot, without
// listing the live Tasks; otherwise it lists them and claims nothing when
// that list fails: a key whose
// earlier Task may still run is not taken for idle. A live Task no
// running row owns holds its key and one slot. It holds the store's lock only
// while it reads and writes the store: it reads the check runs before it
// claims the rows (a row whose SHA changed in between waits with
// ReasonChecksUnread), and it starts the claimed rows' Tasks after
// releasing it (see start). The claims, and the waits it records, are
// written in one transaction fenced by the lease: when the lease was
// lost meanwhile, Tick writes and starts nothing and returns
// store.ErrLeaseLost. A store error in that transaction (other than a
// refused build, which writes nothing) rolls every claim back.
func (s *Scheduler) Tick(ctx context.Context, now time.Time) error {
	rerr := s.retryReleases(ctx)
	return errors.Join(rerr, s.tick(ctx, now))
}

// tick is Tick after the requeues are retried.
func (s *Scheduler) tick(ctx context.Context, now time.Time) error {
	lease, held, err := s.store.AcquireLease(ctx, s.lease.Owner, s.lease.TTL)
	if err != nil || !held {
		return err
	}
	if claimable, err := s.anyClaimable(ctx, now); err != nil || !claimable {
		return err
	}
	live, err := s.liveTasks(ctx)
	if err != nil {
		return err
	}
	commits, free, err := s.commitsToCheck(ctx, now, live)
	if err != nil || !free {
		return err
	}
	reads := s.readChecks(ctx, commits)
	claimed, errs := s.claimDue(ctx, lease, now, reads, live)
	for _, b := range claimed {
		if err := s.start(ctx, b); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// commitsToCheck lists the commits whose check runs the due branch-head
// rows of the idle keys wait on, up to each key's first row that is ready
// without checks. free is false, and commits nil, when no slot is free.
func (s *Scheduler) commitsToCheck(ctx context.Context, now time.Time, live []TaskRef) (commits []commit, free bool, err error) {
	var active []store.ImageBuild
	var occ occupancy
	err = s.store.Locked(ctx, func(tx Tx) error {
		if active, err = tx.ListActive(ctx); err != nil {
			return err
		}
		occ, err = occupied(ctx, tx, active, live)
		return err
	})
	if err != nil {
		return nil, false, err
	}
	if s.freeSlots(occ) == 0 {
		return nil, false, nil
	}
	for _, pending := range idleQueues(active, occ) {
		for _, b := range pending {
			if !due(b, now) {
				continue
			}
			img, gated, reason := s.gate(b)
			if gated {
				commits = append(commits, commit{img.Repository, b.SHA})
				continue
			}
			if reason == "" {
				break
			}
		}
	}
	return commits, true, nil
}

// claimDue marks running, for every idle key while a slot is free, the
// first due row that is ready, under lease, and returns the claimed rows:
// none when the transaction did not commit.
func (s *Scheduler) claimDue(ctx context.Context, lease store.WorkerLease, now time.Time,
	reads map[commit]checkRead, live []TaskRef) ([]store.ImageBuild, []error) {
	var claimed []store.ImageBuild
	var errs []error
	err := s.store.Fenced(ctx, lease, func(tx Tx) error {
		active, err := tx.ListActive(ctx)
		if err != nil {
			return err
		}
		occ, err := occupied(ctx, tx, active, live)
		if err != nil {
			return err
		}
		free := s.freeSlots(occ)
		for _, pending := range idleQueues(active, occ) {
			if len(claimed) == free {
				break
			}
			b, ok, err := s.claimKey(ctx, tx, pending, now, reads)
			switch {
			case err != nil:
				errs = append(errs, err)
			case ok:
				claimed = append(claimed, b)
			}
		}
		return nil
	})
	if err != nil {
		return nil, append(errs, err)
	}
	return claimed, errs
}

// freeSlots is how many more builds may run besides those occ counts:
// none when maxRunning or more already run.
func (s *Scheduler) freeSlots(occ occupancy) int {
	return max(s.maxRunning-occ.running, 0)
}

// idleQueues groups the pending rows of the keys occ does not hold,
// keeping ListActive's order (created_at, then id) and the order in which
// the keys first appear.
func idleQueues(active []store.ImageBuild, occ occupancy) [][]store.ImageBuild {
	index := map[key]int{}
	var queues [][]store.ImageBuild
	for _, b := range active {
		k := keyOf(b)
		if occ.busy[k] || !isPending(b.State) {
			continue
		}
		i, ok := index[k]
		if !ok {
			i = len(queues)
			index[k] = i
			queues = append(queues, nil)
		}
		queues[i] = append(queues[i], b)
	}
	return queues
}

func (s *Scheduler) claimKey(ctx context.Context, tx Tx, pending []store.ImageBuild, now time.Time, reads map[commit]checkRead) (store.ImageBuild, bool, error) {
	for _, b := range pending {
		if !due(b, now) {
			continue
		}
		if ready, reason := s.ready(b, reads); !ready {
			if err := wait(ctx, tx, b, reason); err != nil {
				return store.ImageBuild{}, false, err
			}
			continue
		}
		b.State, b.Reason, b.StartedAt = store.BuildRunning, "", ptr(now)
		if err := tx.Update(ctx, b); err != nil {
			return store.ImageBuild{}, false, err
		}
		return b, true, nil
	}
	return store.ImageBuild{}, false, nil
}

// due: not_before is unset or not in the future.
func due(b store.ImageBuild, now time.Time) bool {
	return b.NotBefore == nil || !b.NotBefore.After(now)
}

// wait marks b waiting with reason, writing only when that changes it.
func wait(ctx context.Context, tx Tx, b store.ImageBuild, reason string) error {
	if b.State == store.BuildWaiting && b.Reason == reason {
		return nil
	}
	b.State, b.Reason = store.BuildWaiting, reason
	return tx.Update(ctx, b)
}
