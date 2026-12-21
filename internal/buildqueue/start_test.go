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

// failing arms the failures of failingTx.
type failing struct {
	// failNamed fails every Update of a row with a Task name.
	failNamed bool
	// failFind fails every FindRequest.
	failFind bool
	// failList fails every ListActive.
	failList bool
	// failRequeue fails every Update putting a row back to queued.
	failRequeue bool
	// hangNamed makes every Update of a row with a Task name wait for its
	// context to be done, as a store too slow for the call's budget.
	hangNamed bool
}

// failingTx fails the calls its failing arms.
type failingTx struct {
	buildqueue.Tx
	f *failing
}

var (
	errDiskFull     = errors.New("disk full")
	errLookupFailed = errors.New("lookup failed")
)

func (f failingTx) Update(ctx context.Context, b store.ImageBuild) error {
	if f.f.failNamed && b.TaskName != "" {
		return errDiskFull
	}
	if f.f.failRequeue && b.State == store.BuildQueued {
		return errDiskFull
	}
	if f.f.hangNamed && b.TaskName != "" {
		<-ctx.Done()
		return ctx.Err()
	}
	return f.Tx.Update(ctx, b)
}

func (f failingTx) FindRequest(ctx context.Context, id string) (store.ImageBuild, error) {
	if f.f.failFind {
		return store.ImageBuild{}, errLookupFailed
	}
	return f.Tx.FindRequest(ctx, id)
}

func (f failingTx) ListActive(ctx context.Context) ([]store.ImageBuild, error) {
	if f.f.failList {
		return nil, errLookupFailed
	}
	return f.Tx.ListActive(ctx)
}

func failingHarness(t *testing.T) (*harness, *failing) {
	t.Helper()
	f := &failing{}
	h := newHarness(t, func(st buildqueue.Store) buildqueue.Store {
		return hookStore{Store: st, wrap: func(tx buildqueue.Tx) buildqueue.Tx { return failingTx{Tx: tx, f: f} }}
	})
	return h, f
}

func TestTickStartsTheTaskWithoutHoldingTheMutex(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.submit(t, manual("m1", "tool", "lab"))
		var during store.ImageBuild
		h.runner.OnStart = func(store.ImageBuild) { during = h.get(t, "m1") }
		h.tick(t)
		if during.State != store.BuildRunning || during.TaskName != "" {
			t.Fatalf("during Start: %s %q, want running with no Task yet", during.State, during.TaskName)
		}
		got := h.get(t, "m1")
		if got.TaskName != buildqueuetest.TaskName("m1", 1) || got.TaskUID != buildqueuetest.TaskUID("m1", 1) {
			t.Fatalf("task = %q uid %q, want %q uid %q", got.TaskName, got.TaskUID,
				buildqueuetest.TaskName("m1", 1), buildqueuetest.TaskUID("m1", 1))
		}
	})
}

func TestACancelDuringStartStopsTheNewTask(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.submit(t, manual("m1", "tool", "lab"))
		h.runner.OnStart = func(store.ImageBuild) {
			if _, err := h.s.Cancel(context.Background(), "m1"); err != nil {
				t.Errorf("Cancel during Start: %v", err)
			}
		}
		h.tick(t)
		got := h.get(t, "m1")
		wantState(t, got, store.BuildCancelled, buildqueue.ReasonCancelled)
		if got.TaskName != "" {
			t.Fatalf("task = %q, want none recorded", got.TaskName)
		}
		if want := []string{buildqueuetest.TaskName("m1", 1)}; !slices.Equal(h.runner.Stopped, want) {
			t.Fatalf("stopped = %v, want %v", h.runner.Stopped, want)
		}
	})
}

func TestAStartErrorAfterACancelLeavesTheRowCancelled(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.submit(t, manual("m1", "tool", "lab"))
		h.runner.StartErr = errors.New("boom")
		h.runner.OnStart = func(store.ImageBuild) {
			if _, err := h.s.Cancel(context.Background(), "m1"); err != nil {
				t.Errorf("Cancel during Start: %v", err)
			}
		}
		err := h.s.Tick(context.Background(), h.clock.Now())
		if err == nil || err.Error() != "start m1: boom" {
			t.Fatalf("Tick = %v, want the start error", err)
		}
		wantState(t, h.get(t, "m1"), store.BuildCancelled, buildqueue.ReasonCancelled)
		if len(h.runner.Stopped) != 0 {
			t.Fatalf("stopped %v", h.runner.Stopped)
		}
	})
}

func TestATaskWhoseNameCannotBeStoredIsStopped(t *testing.T) {
	for name, tc := range map[string]struct {
		stopErr error
		want    string
		stopped []string
		// state and reason m1 is left with.
		state  store.BuildState
		reason string
	}{
		"stopped": {nil, "disk full", []string{buildqueuetest.TaskName("m1", 1)},
			store.BuildQueued, buildqueue.ReasonStartNotRecorded},
		"stop failed": {errors.New("forbidden"), "disk full\nstop img-m1-1: forbidden", nil,
			store.BuildRunning, ""},
	} {
		t.Run(name, func(t *testing.T) {
			h, fs := failingHarness(t)
			h.submit(t, manual("m1", "tool", "lab"))
			fs.failNamed, h.runner.StopErr = true, tc.stopErr
			err := h.s.Tick(context.Background(), h.clock.Now())
			if !errors.Is(err, errDiskFull) || err.Error() != tc.want {
				t.Fatalf("Tick = %v, want %q", err, tc.want)
			}
			got := h.get(t, "m1")
			wantState(t, got, tc.state, tc.reason)
			if got.TaskName != "" {
				t.Fatalf("m1 task = %q, want none", got.TaskName)
			}
			if !slices.Equal(h.runner.Stopped, tc.stopped) {
				t.Fatalf("stopped = %v, want %v", h.runner.Stopped, tc.stopped)
			}
		})
	}
}

// commitFailStore is a Store whose next Locked, once armed, runs fn and
// then reports a failed commit, rolling fn's writes back.
type commitFailStore struct {
	buildqueue.Store
	armed *bool
}

var errCommitFailed = errors.New("commit failed")

func (s commitFailStore) Locked(ctx context.Context, fn func(buildqueue.Tx) error) error {
	if !*s.armed {
		return s.Store.Locked(ctx, fn)
	}
	*s.armed = false
	err := s.Store.Locked(ctx, func(tx buildqueue.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		return errCommitFailed
	})
	if errors.Is(err, errCommitFailed) {
		return errCommitFailed
	}
	return err
}

func TestAStartWhoseRecordDoesNotCommitStopsTheTaskAndRequeues(t *testing.T) {
	armed := false
	h := newHarness(t, func(st buildqueue.Store) buildqueue.Store { return commitFailStore{Store: st, armed: &armed} })
	h.submit(t, manual("m1", "tool", "lab"))
	h.runner.OnStart = func(store.ImageBuild) { armed = true }
	err := h.s.Tick(context.Background(), h.clock.Now())
	if !errors.Is(err, errCommitFailed) || err.Error() != errCommitFailed.Error() {
		t.Fatalf("Tick = %v, want only %v", err, errCommitFailed)
	}
	if want := []string{buildqueuetest.TaskName("m1", 1)}; !slices.Equal(h.runner.Stopped, want) {
		t.Fatalf("stopped = %v, want %v", h.runner.Stopped, want)
	}
	got := h.get(t, "m1")
	wantState(t, got, store.BuildQueued, buildqueue.ReasonStartNotRecorded)
	wantNil(t, "started_at", got.StartedAt)
	wantTime(t, "not_before", got.NotBefore, h.clock.Now().Add(buildqueue.DefaultRetryBaseDelay))
	if got.TaskName != "" {
		t.Fatalf("task = %q, want none", got.TaskName)
	}
	h.clock.Advance(buildqueue.DefaultRetryBaseDelay)
	h.runner.OnStart = nil
	h.tick(t)
	if got := h.get(t, "m1"); got.State != store.BuildRunning || got.TaskName != buildqueuetest.TaskName("m1", 1) {
		t.Fatalf("after the delay: %s %q, want running %q", got.State, got.TaskName, buildqueuetest.TaskName("m1", 1))
	}
}

func TestAFailedStartWhoseUnclaimDoesNotCommitIsRequeued(t *testing.T) {
	armed := false
	h := newHarness(t, func(st buildqueue.Store) buildqueue.Store { return commitFailStore{Store: st, armed: &armed} })
	h.submit(t, manual("m1", "tool", "lab"))
	h.runner.StartErr = errors.New("boom")
	h.runner.OnStart = func(store.ImageBuild) { armed = true }
	err := h.s.Tick(context.Background(), h.clock.Now())
	if want := "start m1: boom\ncommit failed"; err == nil || err.Error() != want {
		t.Fatalf("Tick = %v, want %q", err, want)
	}
	if len(h.runner.Stopped) != 0 {
		t.Fatalf("stopped %v, want none", h.runner.Stopped)
	}
	wantState(t, h.get(t, "m1"), store.BuildQueued, buildqueue.ReasonStartNotRecorded)
}

func TestAFailedRequeueAfterAFailedStartLeavesTheRowRunning(t *testing.T) {
	h, fs := failingHarness(t)
	h.submit(t, manual("m1", "tool", "lab"))
	h.runner.StartErr = errors.New("boom")
	h.runner.OnStart = func(store.ImageBuild) { fs.failRequeue = true }
	err := h.s.Tick(context.Background(), h.clock.Now())
	if want := "start m1: boom\ndisk full\nrequeue m1: disk full"; !errors.Is(err, errDiskFull) || err.Error() != want {
		t.Fatalf("Tick = %v, want %q", err, want)
	}
	if got := h.get(t, "m1"); got.State != store.BuildRunning || got.TaskName != "" {
		t.Fatalf("m1 = %s %q, want still running with no Task", got.State, got.TaskName)
	}
}

func TestARowThatCannotBeReadAfterStartStopsItsTask(t *testing.T) {
	for name, tc := range map[string]struct {
		startErr error
		want     string
		stopped  []string
	}{
		"started":      {nil, "lookup failed\nrequeue m1: lookup failed", []string{buildqueuetest.TaskName("m1", 1)}},
		"start failed": {errors.New("boom"), "start m1: boom\nlookup failed\nrequeue m1: lookup failed", nil},
	} {
		t.Run(name, func(t *testing.T) {
			h, fs := failingHarness(t)
			h.submit(t, manual("m1", "tool", "lab"))
			h.runner.StartErr = tc.startErr
			h.runner.OnStart = func(store.ImageBuild) { fs.failFind = true }
			err := h.s.Tick(context.Background(), h.clock.Now())
			if !errors.Is(err, errLookupFailed) || err.Error() != tc.want {
				t.Fatalf("Tick = %v, want %q", err, tc.want)
			}
			if !slices.Equal(h.runner.Stopped, tc.stopped) {
				t.Fatalf("stopped = %v, want %v", h.runner.Stopped, tc.stopped)
			}
		})
	}
}

// joined lists the causes errors.Join put in err, skipping any layer
// of single-cause joins (Tick's own) first.
func joined(err error) []error {
	for {
		j, ok := err.(interface{ Unwrap() []error })
		if !ok {
			return []error{err}
		}
		causes := j.Unwrap()
		if len(causes) != 1 {
			return causes
		}
		err = causes[0]
	}
}

// testCleanupTimeout is the budget a test exhausts with a hanging store.
const testCleanupTimeout = 10 * time.Millisecond

func TestASlowStoreLeavesTheOrphanStopItsOwnBudget(t *testing.T) {
	h, fs := failingHarness(t)
	buildqueue.SetCleanupTimeout(h.s, testCleanupTimeout)
	h.submit(t, manual("m1", "tool", "lab"))
	fs.hangNamed = true
	err := h.s.Tick(context.Background(), h.clock.Now())
	// The Update's deadline, then the commit's, both the store's budget
	// running out: no Stop error.
	causes := joined(err)
	if len(causes) != 2 || causes[0] != context.DeadlineExceeded || !errors.Is(causes[1], context.DeadlineExceeded) {
		t.Fatalf("Tick = %v, want the Update's and the commit's deadlines only", err)
	}
	if want := []string{buildqueuetest.TaskName("m1", 1)}; !slices.Equal(h.runner.Stopped, want) {
		t.Fatalf("stopped = %v, want %v", h.runner.Stopped, want)
	}
	wantState(t, h.get(t, "m1"), store.BuildQueued, buildqueue.ReasonStartNotRecorded)
}

// shutdownDuringStart returns a context that OnStart cancels after act,
// as a shutdown does while a Task starts.
func shutdownDuringStart(h *harness, act func()) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	h.runner.OnStart = func(store.ImageBuild) {
		act()
		cancel()
	}
	return ctx
}

func TestAShutdownDuringStartStillRecordsTheTask(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.submit(t, manual("m1", "tool", "lab"))
		ctx := shutdownDuringStart(h, func() {})
		if err := h.s.Tick(ctx, h.clock.Now()); err != nil {
			t.Fatalf("Tick = %v, want nil", err)
		}
		got := h.get(t, "m1")
		if got.State != store.BuildRunning || got.TaskName != buildqueuetest.TaskName("m1", 1) {
			t.Fatalf("m1 = %s %q, want running %q", got.State, got.TaskName, buildqueuetest.TaskName("m1", 1))
		}
		if len(h.runner.Stopped) != 0 {
			t.Fatalf("stopped %v", h.runner.Stopped)
		}
	})
}

func TestAShutdownDuringStartStopsATaskCancelledMeanwhile(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.submit(t, manual("m1", "tool", "lab"))
		ctx := shutdownDuringStart(h, func() {
			if _, err := h.s.Cancel(context.Background(), "m1"); err != nil {
				t.Errorf("Cancel during Start: %v", err)
			}
		})
		if err := h.s.Tick(ctx, h.clock.Now()); err != nil {
			t.Fatalf("Tick = %v, want nil", err)
		}
		wantState(t, h.get(t, "m1"), store.BuildCancelled, buildqueue.ReasonCancelled)
		if want := []string{buildqueuetest.TaskName("m1", 1)}; !slices.Equal(h.runner.Stopped, want) {
			t.Fatalf("stopped = %v, want %v", h.runner.Stopped, want)
		}
	})
}

func TestAShutdownDuringAFailedStartRequeuesTheRow(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.submit(t, manual("m1", "tool", "lab"))
		h.runner.StartErr = errors.New("boom")
		ctx := shutdownDuringStart(h, func() {})
		err := h.s.Tick(ctx, h.clock.Now())
		if err == nil || err.Error() != "start m1: boom" {
			t.Fatalf("Tick = %v, want the start error", err)
		}
		got := h.get(t, "m1")
		wantState(t, got, store.BuildQueued, "start failed: boom")
		if got.StartedAt != nil {
			t.Fatalf("started_at = %v, want none", got.StartedAt)
		}
	})
}

// commitLostStore is a Store whose next Locked, once armed, commits fn's
// writes and then reports the commit failed, as a connection lost after
// COMMIT; the Locked after it fails with next, when set.
type commitLostStore struct {
	buildqueue.Store
	armed *bool
	next  *error
}

func (s commitLostStore) Locked(ctx context.Context, fn func(buildqueue.Tx) error) error {
	if *s.next != nil && !*s.armed {
		err := *s.next
		*s.next = nil
		return err
	}
	if !*s.armed {
		return s.Store.Locked(ctx, fn)
	}
	*s.armed = false
	if err := s.Store.Locked(ctx, fn); err != nil {
		return err
	}
	return errCommitFailed
}

func TestAStartWhoseCommitLandedDespiteAnErrorKeepsTheTask(t *testing.T) {
	armed := false
	var next error
	h := newHarness(t, func(st buildqueue.Store) buildqueue.Store {
		return commitLostStore{Store: st, armed: &armed, next: &next}
	})
	h.submit(t, manual("m1", "tool", "lab"))
	h.runner.OnStart = func(store.ImageBuild) { armed = true }
	if err := h.s.Tick(context.Background(), h.clock.Now()); err != nil {
		t.Fatalf("Tick = %v, want nil", err)
	}
	if len(h.runner.Stopped) != 0 {
		t.Fatalf("stopped %v, want none", h.runner.Stopped)
	}
	got := h.get(t, "m1")
	if got.State != store.BuildRunning || got.TaskName != buildqueuetest.TaskName("m1", 1) {
		t.Fatalf("m1 = %s %q, want running %q", got.State, got.TaskName, buildqueuetest.TaskName("m1", 1))
	}
}

func TestAStartWhoseCommitCannotBeReadBackStopsTheTask(t *testing.T) {
	armed := false
	var next error
	h := newHarness(t, func(st buildqueue.Store) buildqueue.Store {
		return commitLostStore{Store: st, armed: &armed, next: &next}
	})
	h.submit(t, manual("m1", "tool", "lab"))
	h.runner.OnStart = func(store.ImageBuild) { armed, next = true, errLookupFailed }
	err := h.s.Tick(context.Background(), h.clock.Now())
	if !errors.Is(err, errCommitFailed) || err.Error() != errCommitFailed.Error() {
		t.Fatalf("Tick = %v, want only %v", err, errCommitFailed)
	}
	if want := []string{buildqueuetest.TaskName("m1", 1)}; !slices.Equal(h.runner.Stopped, want) {
		t.Fatalf("stopped = %v, want %v", h.runner.Stopped, want)
	}
	got := h.get(t, "m1")
	wantState(t, got, store.BuildQueued, buildqueue.ReasonStartNotRecorded)
	if got.TaskName != "" || got.TaskUID != "" {
		t.Fatalf("m1 task = %q uid %q, want none", got.TaskName, got.TaskUID)
	}
}

func TestAShutdownDuringAStartWhoseRecordDoesNotCommitRequeuesTheRow(t *testing.T) {
	armed := false
	h := newHarness(t, func(st buildqueue.Store) buildqueue.Store { return commitFailStore{Store: st, armed: &armed} })
	h.submit(t, manual("m1", "tool", "lab"))
	ctx := shutdownDuringStart(h, func() { armed = true })
	err := h.s.Tick(ctx, h.clock.Now())
	if !errors.Is(err, errCommitFailed) || err.Error() != errCommitFailed.Error() {
		t.Fatalf("Tick = %v, want only %v", err, errCommitFailed)
	}
	if want := []string{buildqueuetest.TaskName("m1", 1)}; !slices.Equal(h.runner.Stopped, want) {
		t.Fatalf("stopped = %v, want %v", h.runner.Stopped, want)
	}
	wantState(t, h.get(t, "m1"), store.BuildQueued, buildqueue.ReasonStartNotRecorded)
}
