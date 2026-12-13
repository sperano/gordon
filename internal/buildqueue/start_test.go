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
	}{
		"stopped":     {nil, "disk full", []string{buildqueuetest.TaskName("m1", 1)}},
		"stop failed": {errors.New("forbidden"), "disk full\nstop img-m1-1: forbidden", nil},
	} {
		t.Run(name, func(t *testing.T) {
			h, fs := failingHarness(t)
			h.submit(t, manual("m1", "tool", "lab"))
			fs.failNamed, h.runner.StopErr = true, tc.stopErr
			err := h.s.Tick(context.Background(), h.clock.Now())
			if !errors.Is(err, errDiskFull) || err.Error() != tc.want {
				t.Fatalf("Tick = %v, want %q", err, tc.want)
			}
			if got := h.get(t, "m1"); got.State != store.BuildRunning || got.TaskName != "" {
				t.Fatalf("m1 = %s %q, want running with no Task (Recover marks it lost)", got.State, got.TaskName)
			}
			if !slices.Equal(h.runner.Stopped, tc.stopped) {
				t.Fatalf("stopped = %v, want %v", h.runner.Stopped, tc.stopped)
			}
		})
	}
}

func TestARowThatCannotBeReadAfterStartStopsItsTask(t *testing.T) {
	for name, tc := range map[string]struct {
		startErr error
		want     string
		stopped  []string
	}{
		"started":      {nil, "lookup failed", []string{buildqueuetest.TaskName("m1", 1)}},
		"start failed": {errors.New("boom"), "start m1: boom\nlookup failed", nil},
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

// testCleanupTimeout is the budget a test exhausts with a hanging store.
const testCleanupTimeout = 10 * time.Millisecond

func TestASlowStoreLeavesTheOrphanStopItsOwnBudget(t *testing.T) {
	h, fs := failingHarness(t)
	buildqueue.SetCleanupTimeout(h.s, testCleanupTimeout)
	h.submit(t, manual("m1", "tool", "lab"))
	fs.hangNamed = true
	err := h.s.Tick(context.Background(), h.clock.Now())
	if !errors.Is(err, context.DeadlineExceeded) || err.Error() != context.DeadlineExceeded.Error() {
		t.Fatalf("Tick = %v, want only the store's deadline", err)
	}
	if want := []string{buildqueuetest.TaskName("m1", 1)}; !slices.Equal(h.runner.Stopped, want) {
		t.Fatalf("stopped = %v, want %v", h.runner.Stopped, want)
	}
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
