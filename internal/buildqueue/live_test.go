package buildqueue_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildqueue/buildqueuetest"
	"github.com/sperano/gordon/internal/store"
)

var errTasksUnread = errors.New("tasks unread")

// liveHarness is a harness whose scheduler reads the live Tasks from the
// returned fake, its store wrapped by wrap (nil: none).
func liveHarness(t *testing.T, wrap func(buildqueue.Store) buildqueue.Store,
	opts ...buildqueue.Option) (*harness, *buildqueuetest.Tasks) {
	t.Helper()
	tasks := &buildqueuetest.Tasks{}
	return newHarness(t, wrap, append(opts, buildqueue.WithLiveTasks(tasks))...), tasks
}

func wantStarted(t *testing.T, h *harness, want ...string) {
	t.Helper()
	if got := h.runner.StartedIDs(); !slices.Equal(got, want) {
		t.Fatalf("started = %v, want %v", got, want)
	}
}

// Two pushes of one image arrive while its first build runs; the first's
// row is cancelled (Stop only queues its Task's deletion), so no row of
// the key runs any more, but its Task does: the second build starts only
// once that Task ended.
func TestASecondPushWaitsForTheFirstBuildsTaskToEnd(t *testing.T) {
	h, tasks := liveHarness(t, nil)
	h.passChecks(shaA)
	h.submit(t, push("p1", "main", shaA))
	h.tick(t)
	tasks.Run("p1", buildqueuetest.TaskName("p1", 1))
	h.submit(t, push("p2", "main", shaB))
	h.submit(t, push("p3", "main", shaC))
	h.passChecks(shaC)
	h.clock.Advance(maxWait)
	if _, err := h.s.Cancel(context.Background(), "p1"); err != nil {
		t.Fatal(err)
	}
	h.tick(t)
	wantStarted(t, h, "p1")
	wantState(t, h.get(t, "p2"), store.BuildQueued, "")
	tasks.End(buildqueuetest.TaskName("p1", 1))
	h.tick(t)
	wantStarted(t, h, "p1", "p2")
	if b := h.get(t, "p3"); b.ID != "p2" || b.SHA != shaC {
		t.Fatalf("p3 is in %s at %s, want p2 building %s", b.ID, b.SHA, shaC)
	}
}

// A build whose start could not be recorded is put back to queued while
// the Task its start created may run: a build of another branch of the
// key, due before it, waits for that Task; the requeued build then starts
// again first.
func TestARequeuedBuildsLiveTaskHoldsItsKey(t *testing.T) {
	f := &failing{failNamed: true}
	h, tasks := liveHarness(t, func(st buildqueue.Store) buildqueue.Store {
		return hookStore{Store: st, wrap: func(tx buildqueue.Tx) buildqueue.Tx { return failingTx{Tx: tx, f: f} }}
	})
	h.runner.OnStart = func(b store.ImageBuild) { tasks.Run(b.ID, buildqueuetest.TaskName(b.ID, b.Attempt)) }
	h.passChecks(shaA)
	h.submit(t, push("p1", "main", shaA))
	if err := h.s.Tick(context.Background(), h.clock.Now()); !errors.Is(err, errDiskFull) {
		t.Fatalf("Tick = %v, want %v", err, errDiskFull)
	}
	f.failNamed = false
	h.runner.OnStart = nil
	wantState(t, h.get(t, "p1"), store.BuildQueued, buildqueue.ReasonStartNotRecorded)
	h.clock.Advance(time.Second)
	h.submit(t, push("d1", "dev", shaB))
	h.passChecks(shaB)
	h.clock.Advance(maxWait)
	h.tick(t)
	wantStarted(t, h, "p1")
	wantState(t, h.get(t, "d1"), store.BuildQueued, "")
	tasks.End(buildqueuetest.TaskName("p1", 1))
	h.clock.Advance(buildqueue.DefaultRetryBaseDelay)
	h.tick(t)
	wantStarted(t, h, "p1", "p1")
	wantState(t, h.get(t, "d1"), store.BuildQueued, "")
}

// A manual build failed past its deadline leaves its Task to be deleted:
// the next build of its key waits for it.
func TestAFailedBuildsLiveTaskHoldsItsKey(t *testing.T) {
	h, tasks := liveHarness(t, nil)
	h.submit(t, manual("m1", "plain", "prod"))
	h.tick(t)
	tasks.Run("m1", buildqueuetest.TaskName("m1", 1))
	h.complete(t, "m1", buildqueue.StatusFailed, "deadline")
	h.submit(t, manual("m2", "plain", "prod"))
	h.tick(t)
	wantStarted(t, h, "m1")
	tasks.End(buildqueuetest.TaskName("m1", 1))
	h.tick(t)
	wantStarted(t, h, "m1", "m2")
}

// A live Task no running row owns takes a slot, counted once however
// often the list names it: with two slots, one other build starts.
func TestALiveTaskOfACancelledBuildTakesOneSlot(t *testing.T) {
	h, tasks := liveHarness(t, nil, buildqueue.WithMaxRunning(2))
	h.submit(t, manual("m1", "tool", "lab"))
	h.tick(t)
	name := buildqueuetest.TaskName("m1", 1)
	tasks.Run("m1", name)
	tasks.Run("m1", name)
	if _, err := h.s.Cancel(context.Background(), "m1"); err != nil {
		t.Fatal(err)
	}
	h.submit(t, manual("m2", "plain", "prod"))
	h.submit(t, manual("m3", "extra", "lab"))
	h.tick(t)
	wantStarted(t, h, "m1", "m2")
	wantState(t, h.get(t, "m3"), store.BuildQueued, "")
}

// A running row's own Task is counted with the row, once: the Task it
// recorded, and the Task of a start not recorded yet (no Task name).
func TestARunningBuildsOwnLiveTaskIsCountedOnce(t *testing.T) {
	h, tasks := liveHarness(t, nil, buildqueue.WithMaxRunning(3))
	h.submit(t, manual("m1", "tool", "lab"))
	h.tick(t)
	tasks.Run("m1", buildqueuetest.TaskName("m1", 1))
	unrecorded := row("r1", "plain", store.BuildRunning, 0)
	started := h.clock.Now()
	unrecorded.StartedAt = &started
	h.insert(t, unrecorded)
	tasks.Run("r1", buildqueuetest.TaskName("r1", 1))
	h.submit(t, manual("m3", "extra", "lab"))
	h.tick(t)
	wantStarted(t, h, "m1", "m3")
}

// A live Task of a build the store does not have holds nothing.
func TestALiveTaskOfAnUnknownBuildHoldsNothing(t *testing.T) {
	h, tasks := liveHarness(t, nil, buildqueue.WithMaxRunning(1))
	tasks.Run("gone", "img-gone-1")
	h.submit(t, manual("m1", "tool", "lab"))
	h.tick(t)
	wantStarted(t, h, "m1")
}

// A tick that cannot list the live Tasks claims nothing.
func TestTickClaimsNothingWithoutTheLiveTasks(t *testing.T) {
	h, tasks := liveHarness(t, nil)
	tasks.Err = errTasksUnread
	h.submit(t, manual("m1", "tool", "lab"))
	err := h.s.Tick(context.Background(), h.clock.Now())
	if !errors.Is(err, errTasksUnread) || err.Error() != "list the live build tasks: tasks unread" {
		t.Fatalf("Tick = %v, want list the live build tasks: tasks unread", err)
	}
	wantStarted(t, h)
	wantState(t, h.get(t, "m1"), store.BuildQueued, "")
}

// A tick whose read of a live Task's row fails claims nothing.
func TestTickClaimsNothingWhenALiveTasksRowIsUnread(t *testing.T) {
	f := &failing{}
	h, tasks := liveHarness(t, func(st buildqueue.Store) buildqueue.Store {
		return hookStore{Store: st, wrap: func(tx buildqueue.Tx) buildqueue.Tx { return failingTx{Tx: tx, f: f} }}
	})
	tasks.Run("gone", "img-gone-1")
	h.submit(t, manual("m1", "tool", "lab"))
	f.failFind = true
	err := h.s.Tick(context.Background(), h.clock.Now())
	f.failFind = false
	if !errors.Is(err, errLookupFailed) {
		t.Fatalf("Tick = %v, want %v", err, errLookupFailed)
	}
	wantStarted(t, h)
	wantState(t, h.get(t, "m1"), store.BuildQueued, "")
}

// A tick whose read of the active rows fails lists no Task and claims
// nothing.
func TestTickListsNoTaskWhenTheActiveRowsAreUnread(t *testing.T) {
	f := &failing{}
	h, tasks := liveHarness(t, func(st buildqueue.Store) buildqueue.Store {
		return hookStore{Store: st, wrap: func(tx buildqueue.Tx) buildqueue.Tx { return failingTx{Tx: tx, f: f} }}
	})
	h.submit(t, manual("m1", "tool", "lab"))
	f.failList = true
	err := h.s.Tick(context.Background(), h.clock.Now())
	f.failList = false
	if !errors.Is(err, errLookupFailed) {
		t.Fatalf("Tick = %v, want %v", err, errLookupFailed)
	}
	if tasks.Calls != 0 {
		t.Fatalf("Live calls = %d, want 0", tasks.Calls)
	}
	wantStarted(t, h)
	wantState(t, h.get(t, "m1"), store.BuildQueued, "")
}
