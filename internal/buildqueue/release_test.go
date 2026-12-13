package buildqueue_test

import (
	"context"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/store"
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
