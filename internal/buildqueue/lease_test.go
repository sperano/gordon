package buildqueue_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// leaseFor is a lease that does not expire during a test.
func leaseFor(owner string) buildqueue.Option {
	return buildqueue.WithLease(buildqueue.Lease{Owner: owner, TTL: time.Hour})
}

// TestTickDecidesNothingWhileAnotherWorkerHoldsTheLease: a second
// worker's tick neither claims nor marks waiting while the first holds
// the lease; once the lease expired, it takes it and starts the build.
func TestTickDecidesNothingWhileAnotherWorkerHoldsTheLease(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.tick(t) // worker-a takes the lease with nothing to start
		h.submit(t, manual("m1", "tool", "lab"))
		h.submit(t, push("p1", "main", shaA))
		other := h.with(leaseFor("worker-b"))
		other.tick(t)
		if got := other.runner.StartedIDs(); len(got) != 0 {
			t.Fatalf("worker-b started %v without the lease", got)
		}
		wantState(t, h.get(t, "m1"), store.BuildQueued, "")
		wantState(t, h.get(t, "p1"), store.BuildQueued, "")
		if other.heads.Calls != 0 {
			t.Fatalf("worker-b read checks %d times without the lease", other.heads.Calls)
		}
		storetest.Exec(t, h.dbURL, `UPDATE worker_leases SET lease_until = now() - interval '1 second'`)
		other.tick(t)
		if got, want := other.runner.StartedIDs(), []string{"m1"}; !slices.Equal(got, want) {
			t.Fatalf("worker-b started %v once the lease expired, want %v", got, want)
		}
	}, leaseFor("worker-a"))
}

// TestTickThatLostItsLeaseWritesNothing: a lease taken over while the
// tick reads the check runs fences its claims: nothing is claimed,
// marked waiting or started, and the tick reports the lost lease.
func TestTickThatLostItsLeaseWritesNothing(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.submit(t, push("p1", "main", shaA))
		h.clock.Advance(time.Second)
		h.submit(t, manual("m1", "tool", "lab"))
		h.heads.OnChecks = func(string, string) {
			storetest.Exec(t, h.dbURL, `UPDATE worker_leases SET lease_until = now() - interval '1 second'`)
			if _, held, err := h.db.AcquireWorkerLease(context.Background(), store.LeaseImageBuilds,
				"worker-b", time.Hour); err != nil || !held {
				t.Errorf("worker-b AcquireWorkerLease = %v, %v", held, err)
			}
		}
		err := h.s.Tick(context.Background(), h.clock.Now())
		if !errors.Is(err, store.ErrLeaseLost) {
			t.Fatalf("Tick = %v, want ErrLeaseLost", err)
		}
		if got := h.runner.StartedIDs(); len(got) != 0 {
			t.Fatalf("started %v after losing the lease", got)
		}
		wantState(t, h.get(t, "p1"), store.BuildQueued, "")
		wantState(t, h.get(t, "m1"), store.BuildQueued, "")
	}, leaseFor("worker-a"))
}
