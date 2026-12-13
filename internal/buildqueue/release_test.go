package buildqueue_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildqueue/buildqueuetest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// failRequeueOnce leaves m1 running with no Task: its Start fails and
// the requeues of that start fail too.
func failRequeueOnce(t *testing.T) (*harness, *failing) {
	t.Helper()
	h, fs := failingHarness(t)
	h.submit(t, manual("m1", "tool", "lab"))
	h.runner.StartErr = errors.New("boom")
	h.runner.OnStart = func(store.ImageBuild) { fs.failRequeue = true }
	if err := h.s.Tick(context.Background(), h.clock.Now()); !errors.Is(err, errDiskFull) {
		t.Fatalf("Tick = %v, want %v", err, errDiskFull)
	}
	h.runner.StartErr, h.runner.OnStart = nil, nil
	return h, fs
}

func TestTheNextTickRetriesAFailedRequeue(t *testing.T) {
	h, fs := failRequeueOnce(t)
	fs.failRequeue = false
	h.tick(t)
	got := h.get(t, "m1")
	wantState(t, got, store.BuildQueued, buildqueue.ReasonStartNotRecorded)
	wantTime(t, "not_before", got.NotBefore, h.clock.Now().Add(buildqueue.DefaultRetryBaseDelay))
}

func TestARequeueThatFailsAgainIsKeptForTheTickAfter(t *testing.T) {
	h, fs := failRequeueOnce(t)
	err := h.s.Tick(context.Background(), h.clock.Now())
	if want := "requeue m1: disk full"; !errors.Is(err, errDiskFull) || err.Error() != want {
		t.Fatalf("second Tick = %v, want %q", err, want)
	}
	if got := h.get(t, "m1"); got.State != store.BuildRunning || got.TaskName != "" {
		t.Fatalf("m1 = %s %q, want still running with no Task", got.State, got.TaskName)
	}
	fs.failRequeue = false
	h.tick(t)
	wantState(t, h.get(t, "m1"), store.BuildQueued, buildqueue.ReasonStartNotRecorded)
}

func TestARetriedRequeueLeavesARowCancelledMeanwhile(t *testing.T) {
	h, fs := failRequeueOnce(t)
	fs.failRequeue = false
	if _, err := h.s.Cancel(context.Background(), "m1"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	h.tick(t)
	wantState(t, h.get(t, "m1"), store.BuildCancelled, buildqueue.ReasonCancelled)
}

// TestTheNextTickRequeuesARowThatStillNamesTheStoppedTask: a record
// that landed though its commit failed, whose read-back failed too,
// leaves the row naming the stopped Task; when its requeue fails, the
// next tick's retry takes that row back all the same.
func TestTheNextTickRequeuesARowThatStillNamesTheStoppedTask(t *testing.T) {
	armed := false
	var next error
	fs := &failing{}
	h := newHarness(t, func(st buildqueue.Store) buildqueue.Store {
		hooked := hookStore{Store: st, wrap: func(tx buildqueue.Tx) buildqueue.Tx { return failingTx{Tx: tx, f: fs} }}
		return commitLostStore{Store: hooked, armed: &armed, next: &next}
	})
	h.submit(t, manual("m1", "tool", "lab"))
	h.runner.OnStart = func(store.ImageBuild) { armed, next, fs.failRequeue = true, errLookupFailed, true }
	err := h.s.Tick(context.Background(), h.clock.Now())
	if !errors.Is(err, errCommitFailed) || !errors.Is(err, errDiskFull) {
		t.Fatalf("Tick = %v, want %v and %v", err, errCommitFailed, errDiskFull)
	}
	task := buildqueuetest.TaskName("m1", 1)
	if got := h.get(t, "m1"); got.State != store.BuildRunning || got.TaskName != task {
		t.Fatalf("m1 = %s %q, want running %q", got.State, got.TaskName, task)
	}
	h.runner.OnStart, fs.failRequeue = nil, false
	h.tick(t)
	got := h.get(t, "m1")
	wantState(t, got, store.BuildQueued, buildqueue.ReasonStartNotRecorded)
	if got.TaskName != "" || got.TaskUID != "" {
		t.Fatalf("m1 task = %q uid %q, want none", got.TaskName, got.TaskUID)
	}
}

// TestARequeueIsRetriedWhileAnotherWorkerHoldsTheLease: the retry runs
// before the lease is taken, so a tick without the lease still frees the
// row, and starts nothing.
func TestARequeueIsRetriedWhileAnotherWorkerHoldsTheLease(t *testing.T) {
	h, fs := failRequeueOnce(t)
	storetest.Exec(t, h.dbURL, `UPDATE worker_leases SET lease_until = now() - interval '1 second'`)
	if _, held, err := h.db.AcquireWorkerLease(context.Background(), store.LeaseImageBuilds,
		"worker-b", time.Hour); err != nil || !held {
		t.Fatalf("worker-b AcquireWorkerLease = %v, %v", held, err)
	}
	fs.failRequeue = false
	h.clock.Advance(buildqueue.DefaultRetryBaseDelay)
	h.tick(t)
	wantState(t, h.get(t, "m1"), store.BuildQueued, buildqueue.ReasonStartNotRecorded)
	if got := h.runner.StartedIDs(); len(got) != 0 {
		t.Fatalf("started %v without the lease, though m1 is due", got)
	}
}
