package buildqueue_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildqueue/buildqueuetest"
	"github.com/sperano/gordon/internal/store"
)

func TestCancelOfABuildThatFinishedDuringStop(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		b := h.running(t, "m1")
		h.runner.OnStop = func(task string) {
			err := h.s.Completed(context.Background(), "m1", buildqueue.Result{Status: buildqueue.StatusSucceeded, TaskName: task})
			if err != nil {
				t.Errorf("Completed during Stop: %v", err)
			}
		}
		_, err := h.s.Cancel(context.Background(), "m1")
		if !errors.Is(err, buildqueue.ErrNotCancellable) || err.Error() != "build is finished, it cannot be cancelled: m1 is succeeded" {
			t.Fatalf("Cancel = %v", err)
		}
		wantState(t, h.get(t, "m1"), store.BuildSucceeded, "")
		if !slices.Equal(h.runner.Stopped, []string{b.TaskName}) {
			t.Fatalf("stopped = %v, want [%s]", h.runner.Stopped, b.TaskName)
		}
	})
}

func TestCancelOfABuildRetriedDuringStopCancelsTheRetry(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.runningHead(t, "p1", shaA)
		first := h.get(t, "p1").TaskName
		h.runner.OnStop = func(task string) {
			h.runner.OnStop = nil
			err := h.s.Completed(context.Background(), "p1", buildqueue.Result{Status: buildqueue.StatusFailed, TaskName: task, Reason: "x"})
			if err != nil {
				t.Errorf("Completed during Stop: %v", err)
			}
		}
		b, err := h.s.Cancel(context.Background(), "p1")
		if err != nil {
			t.Fatal(err)
		}
		if b.Attempt != 2 {
			t.Fatalf("cancelled attempt %d, want the retry (2)", b.Attempt)
		}
		wantState(t, h.get(t, "p1"), store.BuildCancelled, buildqueue.ReasonCancelled)
		if !slices.Equal(h.runner.Stopped, []string{first}) {
			t.Fatalf("stopped = %v, want [%s]", h.runner.Stopped, first)
		}
		if want := []string{"p1/1"}; !slices.Equal(h.runner.StoppedAttempts(), want) {
			t.Fatalf("stopped attempts = %v, want %v", h.runner.StoppedAttempts(), want)
		}
	})
}

func TestCancelOfABuildRetriedAndRestartedDuringStopStopsTheRetry(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.runningHead(t, "p1", shaA)
		first := h.get(t, "p1").TaskName
		h.runner.OnStop = func(task string) {
			h.runner.OnStop = nil
			err := h.s.Completed(context.Background(), "p1", buildqueue.Result{Status: buildqueue.StatusFailed, TaskName: task, Reason: "x"})
			if err != nil {
				t.Errorf("Completed during Stop: %v", err)
			}
			if err := h.s.Tick(context.Background(), h.clock.Advance(buildqueue.DefaultRetryBaseDelay)); err != nil {
				t.Errorf("Tick during Stop: %v", err)
			}
		}
		b, err := h.s.Cancel(context.Background(), "p1")
		if err != nil {
			t.Fatal(err)
		}
		second := buildqueuetest.TaskName("p1", 2)
		if b.Attempt != 2 || b.TaskName != second {
			t.Fatalf("cancelled attempt %d task %q, want the restarted retry (2, %s)", b.Attempt, b.TaskName, second)
		}
		wantState(t, h.get(t, "p1"), store.BuildCancelled, buildqueue.ReasonCancelled)
		if want := []string{first, second}; !slices.Equal(h.runner.Stopped, want) {
			t.Fatalf("stopped = %v, want %v", h.runner.Stopped, want)
		}
		if want := []string{"p1/1", "p1/2"}; !slices.Equal(h.runner.StoppedAttempts(), want) {
			t.Fatalf("stopped attempts = %v, want %v", h.runner.StoppedAttempts(), want)
		}
	})
}

func TestCancelByOfABuildRetriedDuringStopRecordsWhoOnTheRetry(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.runningHead(t, "p1", shaA)
		h.runner.OnStop = func(task string) {
			h.runner.OnStop = nil
			err := h.s.Completed(context.Background(), "p1", buildqueue.Result{Status: buildqueue.StatusFailed, TaskName: task, Reason: "x"})
			if err != nil {
				t.Errorf("Completed during Stop: %v", err)
			}
		}
		b, err := h.s.CancelBy(context.Background(), "p1", "eric")
		if err != nil {
			t.Fatal(err)
		}
		if b.Attempt != 2 || b.CancelledBy != "eric" {
			t.Fatalf("cancelled attempt %d by %q, want the retry (2) by eric", b.Attempt, b.CancelledBy)
		}
		if got := h.get(t, "p1"); got.State != store.BuildCancelled || got.CancelledBy != "eric" {
			t.Fatalf("stored %s by %q, want cancelled by eric", got.State, got.CancelledBy)
		}
	})
}
