package buildqueue_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/store"
)

var errStartRefused = errors.New("start refused")

func wantLiveCalls(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("Live calls = %d, want %d", got, want)
	}
}

// A tick with no pending row lists no live Tasks.
func TestTickListsNoLiveTasksWithNothingPending(t *testing.T) {
	h, tasks := liveHarness(t, nil)
	h.tick(t)
	wantLiveCalls(t, tasks.Calls, 0)
}

// A tick whose only pending row is not due yet lists no live Tasks; once
// the row is due, it lists them and starts it.
func TestTickListsNoLiveTasksBeforeAPendingRowIsDue(t *testing.T) {
	h, tasks := liveHarness(t, nil)
	h.runner.StartErr = errStartRefused
	h.submit(t, manual("m1", "tool", "lab"))
	if err := h.s.Tick(context.Background(), h.clock.Now()); !errors.Is(err, errStartRefused) {
		t.Fatalf("Tick = %v, want %v", err, errStartRefused)
	}
	h.runner.StartErr = nil
	wantLiveCalls(t, tasks.Calls, 1)
	h.tick(t)
	wantLiveCalls(t, tasks.Calls, 1)
	h.clock.Advance(buildqueue.DefaultRetryBaseDelay)
	h.tick(t)
	wantLiveCalls(t, tasks.Calls, 2)
	wantState(t, h.get(t, "m1"), store.BuildRunning, "")
}

// A tick whose running rows fill every slot lists no live Tasks, whatever
// is pending.
func TestTickListsNoLiveTasksWhenTheRunningRowsFillTheSlots(t *testing.T) {
	h, tasks := liveHarness(t, nil, buildqueue.WithMaxRunning(1))
	h.submit(t, manual("m1", "tool", "lab"))
	h.tick(t)
	wantLiveCalls(t, tasks.Calls, 1)
	h.clock.Advance(time.Second)
	h.submit(t, manual("m2", "extra", "lab"))
	h.tick(t)
	wantLiveCalls(t, tasks.Calls, 1)
	wantState(t, h.get(t, "m2"), store.BuildQueued, "")
}
