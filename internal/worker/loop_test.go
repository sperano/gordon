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
