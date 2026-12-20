package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/logging"
)

// drainedLoop runs LoopDrained with grace over a tick that claims one
// row, then waits for ctx; drain sees the work context the row runs
// under. It returns a channel closed once the second tick waits, and one
// closed once LoopDrained returned.
func drainedLoop(ctx context.Context, grace time.Duration, drain func(work context.Context)) (
	waiting, done <-chan struct{}) {
	wait, end := make(chan struct{}), make(chan struct{})
	var work context.Context
	ticks := 0
	go func() {
		LoopDrained(ctx, "test", grace, time.Hour, logging.New(io.Discard, slog.LevelInfo),
			func(claim, w context.Context) (int, error) {
				work = w
				if ticks++; ticks == 1 {
					return 1, nil
				}
				close(wait)
				<-claim.Done()
				return 0, nil
			}, func() { drain(work) })
		close(end)
	}()
	return wait, end
}

// TestLoopDrainedWaitsForItsWorkWithinGrace: once ctx ends, the loop
// drains its rows still running, their work context live, before it
// returns.
func TestLoopDrainedWaitsForItsWorkWithinGrace(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	draining, release := make(chan error, 1), make(chan struct{})
	waiting, done := drainedLoop(ctx, time.Hour, func(work context.Context) {
		draining <- work.Err()
		<-release
	})
	<-waiting
	cancel()
	if err := <-draining; err != nil {
		t.Fatalf("work context ended with %v while draining within the grace, want live", err)
	}
	select {
	case <-done:
		t.Fatal("LoopDrained returned while draining")
	default:
	}
	close(release)
	<-done
}

// TestLoopDrainedCancelsWorkAfterGrace: rows still running once the
// grace passed see their work context cancelled.
func TestLoopDrainedCancelsWorkAfterGrace(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var workErr error
	waiting, done := drainedLoop(ctx, time.Millisecond, func(work context.Context) {
		<-work.Done()
		workErr = work.Err()
	})
	<-waiting
	cancel()
	<-done
	if !errors.Is(workErr, context.Canceled) {
		t.Fatalf("work context ended with %v, want cancelled once the grace passed", workErr)
	}
}
