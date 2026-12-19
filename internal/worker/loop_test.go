package worker

import (
	"bytes"
	"context"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/logging"
)

// loopIdle is long enough that a loop test never reaches its idle wait.
const loopIdle = time.Hour

// graceGuard bounds a drain's wait for the work context's end: a failure
// guard, never a synchronization.
const graceGuard = 10 * time.Second

// TestLoopDrainingDrainsBeforeItReturns: once its context ends,
// LoopDraining calls drain once, after the last tick, with the work
// context not cancelled yet, and returns after it.
func TestLoopDrainingDrainsBeforeItReturns(t *testing.T) {
	run, stop := context.WithCancel(ctx)
	var steps []string
	var work context.Context
	tick := func(_, w context.Context) (int, error) {
		steps = append(steps, "tick")
		work = w
		stop()
		return 1, nil
	}
	drain := func() {
		steps = append(steps, "drain")
		if work.Err() != nil {
			t.Error("work cancelled before the drain")
		}
	}
	LoopDraining(run, "test", loopIdle, loopIdle, logging.New(&bytes.Buffer{}, slog.LevelDebug), tick, drain)
	if want := []string{"tick", "drain"}; !reflect.DeepEqual(steps, want) {
		t.Fatalf("steps %v, want %v", steps, want)
	}
	if work.Err() == nil {
		t.Fatal("work not cancelled once the loop returned")
	}
}

// TestLoopDrainingCancelsWorkAfterGrace: a drain still running when
// grace runs out sees the work context cancelled, and the loop returns
// once the drain does.
func TestLoopDrainingCancelsWorkAfterGrace(t *testing.T) {
	run, stop := context.WithCancel(ctx)
	var work context.Context
	tick := func(_, w context.Context) (int, error) {
		work = w
		stop()
		return 1, nil
	}
	drained := false
	drain := func() {
		select {
		case <-work.Done():
			drained = true
		case <-time.After(graceGuard):
			t.Error("work not cancelled after grace")
		}
	}
	LoopDraining(run, "test", 0, loopIdle, logging.New(&bytes.Buffer{}, slog.LevelDebug), tick, drain)
	if !drained {
		t.Fatal("loop returned before the drain saw the work cancelled")
	}
}
