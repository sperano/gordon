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

func TestTickStartsADueRow(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.submit(t, manual("m1", "tool", "lab"))
		now := h.clock.Advance(time.Second)
		h.tick(t)
		got := h.get(t, "m1")
		wantState(t, got, store.BuildRunning, "")
		wantTime(t, "started_at", got.StartedAt, now)
		if got.TaskName != buildqueuetest.TaskName("m1", 1) {
			t.Fatalf("task_name = %q", got.TaskName)
		}
		if started := h.runner.Started; len(started) != 1 || started[0].State != store.BuildRunning {
			t.Fatalf("Runner.Start got %+v, want m1 already running", started)
		}
	})
}

func TestTickWaitsForNotBefore(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.passChecks(shaA)
		h.occupy(t, "app")
		h.submit(t, push("p1", "main", shaA))
		h.complete(t, "m0", buildqueue.StatusSucceeded, "")
		h.clock.Advance(quiet - time.Second)
		h.tick(t)
		wantState(t, h.get(t, "p1"), store.BuildQueued, "")
		if h.heads.Calls != 0 {
			t.Fatalf("checks read %d times before the row is due", h.heads.Calls)
		}
		h.clock.Advance(time.Second)
		h.tick(t)
		wantState(t, h.get(t, "p1"), store.BuildRunning, "")
	})
}

func TestOneRunningBuildPerKeyInCreationOrder(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		for i, id := range []string{"m1", "m2", "m3"} {
			h.clock.Advance(time.Duration(i) * time.Second)
			h.submit(t, manual(id, "tool", "lab"))
		}
		h.submit(t, manual("o1", "app", "prod"))
		h.tick(t)
		h.tick(t)
		if got := h.runner.StartedIDs(); !slices.Equal(got, []string{"m1", "o1"}) {
			t.Fatalf("started = %v, want [m1 o1]: one per key", got)
		}
		h.complete(t, "m1", buildqueue.StatusSucceeded, "")
		h.tick(t)
		h.complete(t, "m2", buildqueue.StatusSucceeded, "")
		h.tick(t)
		if got := h.runner.StartedIDs(); !slices.Equal(got, []string{"m1", "o1", "m2", "m3"}) {
			t.Fatalf("started = %v, want m2 then m3 after m1", got)
		}
	})
}

func TestTickGatesABranchHeadOnItsChecks(t *testing.T) {
	cases := []struct {
		name   string
		runs   []buildqueue.CheckRun
		reason string
	}{
		{"none", nil, "missing required checks: lint, test"},
		{"running", []buildqueue.CheckRun{{Name: "test", Status: "in_progress"}, {Name: "lint", Status: "queued"}},
			"unfinished required checks: lint, test"},
		{"failed", []buildqueue.CheckRun{{Name: "test", Status: "completed", Conclusion: "failure"},
			{Name: "lint", Status: "completed", Conclusion: "success"}}, "failed required checks: test"},
		{"cancelled and missing", []buildqueue.CheckRun{{Name: "lint", Status: "completed", Conclusion: "cancelled"}},
			"missing required checks: test"},
		{"missing before unfinished", []buildqueue.CheckRun{{Name: "test", Status: "in_progress"}},
			"missing required checks: lint"},
		{"unfinished before failed", []buildqueue.CheckRun{{Name: "test", Status: "in_progress"},
			{Name: "lint", Status: "completed", Conclusion: "failure"}}, "unfinished required checks: test"},
		{"failed, sorted", []buildqueue.CheckRun{{Name: "test", Status: "completed", Conclusion: "failure"},
			{Name: "lint", Status: "completed", Conclusion: "timed_out"}}, "failed required checks: lint, test"},
		{"neutral and skipped pass", []buildqueue.CheckRun{{Name: "test", Status: "completed", Conclusion: "neutral"},
			{Name: "lint", Status: "completed", Conclusion: "skipped"}, {Name: "other", Status: "in_progress"}}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eachStore(t, func(t *testing.T, h *harness) {
				h.heads.Set("sperano/app", shaA, tc.runs...)
				h.submit(t, push("p1", "main", shaA))
				h.clock.Advance(quiet)
				h.tick(t)
				if tc.reason == "" {
					wantState(t, h.get(t, "p1"), store.BuildRunning, "")
					return
				}
				wantState(t, h.get(t, "p1"), store.BuildWaiting, tc.reason)
				if len(h.runner.Started) != 0 {
					t.Fatalf("started %v", h.runner.StartedIDs())
				}
			})
		})
	}
}

func TestAWaitingRowIsCheckedAgainOnTheNextTick(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.heads.Set("sperano/app", shaA, buildqueue.CheckRun{Name: "test", Status: "completed", Conclusion: "failure"},
			buildqueue.CheckRun{Name: "lint", Status: "completed", Conclusion: "success"})
		h.submit(t, push("p1", "main", shaA))
		h.clock.Advance(quiet)
		h.tick(t)
		h.tick(t)
		wantState(t, h.get(t, "p1"), store.BuildWaiting, "failed required checks: test")
		if h.heads.Calls != 2 {
			t.Fatalf("checks read %d times, want once per tick", h.heads.Calls)
		}
		h.passChecks(shaA)
		h.tick(t)
		wantState(t, h.get(t, "p1"), store.BuildRunning, "")
	})
}

func TestAWaitingRowDoesNotHoldBackTheRowsBehindIt(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.submit(t, push("p1", "main", shaA))
		h.clock.Advance(quiet)
		h.submit(t, manual("m1", "app", "prod"))
		h.tick(t)
		wantState(t, h.get(t, "p1"), store.BuildWaiting, "missing required checks: lint, test")
		wantState(t, h.get(t, "m1"), store.BuildRunning, "")
	})
}

func TestTickWaitsWhenTheChecksCannotBeRead(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.heads.Err = errors.New("github: 502")
		h.submit(t, push("p1", "main", shaA))
		h.clock.Advance(quiet)
		h.tick(t)
		wantState(t, h.get(t, "p1"), store.BuildWaiting, "reading checks: github: 502")
	})
}

func TestTickWaitsOnABranchHeadTheCatalogueNoLongerHas(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.insert(t, store.ImageBuild{ID: "g1", Image: "gone", Environment: "prod", Kind: store.BuildBranchHead,
			Ref: shaA, Branch: "main", SHA: shaA, State: store.BuildQueued, RequestedBy: "github",
			Source: store.BuildSourcePush, CreatedAt: t0})
		h.tick(t)
		wantState(t, h.get(t, "g1"), store.BuildWaiting, `unknown image "gone"`)
	})
}

func TestABranchHeadWithoutRequiredChecksStartsWithoutReadingThem(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		r := push("p1", "main", shaA)
		r.Image = "plain"
		h.submit(t, r)
		h.clock.Advance(time.Hour)
		h.tick(t)
		wantState(t, h.get(t, "p1"), store.BuildRunning, "")
		if h.heads.Calls != 0 {
			t.Fatalf("checks read %d times", h.heads.Calls)
		}
	})
}

func TestAStartErrorLeavesTheRowQueuedForItsRetryDelay(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.submit(t, manual("m1", "tool", "lab"))
		h.submit(t, manual("m2", "tool", "lab"))
		h.runner.StartErr = errors.New("apiserver unavailable")
		err := h.s.Tick(context.Background(), h.clock.Now())
		if err == nil || err.Error() != "start m1: apiserver unavailable" {
			t.Fatalf("Tick = %v, want the start error", err)
		}
		got := h.get(t, "m1")
		wantState(t, got, store.BuildQueued, "start failed: apiserver unavailable")
		wantNil(t, "started_at", got.StartedAt)
		wantTime(t, "not_before", got.NotBefore, h.clock.Now().Add(buildqueue.DefaultRetryBaseDelay))
		wantState(t, h.get(t, "m2"), store.BuildQueued, "")
		h.runner.StartErr = nil
		// Within the delay, the key's next due row starts instead.
		h.tick(t)
		wantState(t, h.get(t, "m1"), store.BuildQueued, "start failed: apiserver unavailable")
		wantState(t, h.get(t, "m2"), store.BuildRunning, "")
		h.complete(t, "m2", buildqueue.StatusSucceeded, "")
		h.clock.Advance(buildqueue.DefaultRetryBaseDelay)
		h.tick(t)
		wantState(t, h.get(t, "m1"), store.BuildRunning, "")
	})
}

func TestAStartErrorOfOneKeyDoesNotStopTheOthers(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.submit(t, manual("m1", "tool", "lab"))
		h.submit(t, manual("o1", "app", "prod"))
		h.runner.StartErr = errors.New("boom")
		err := h.s.Tick(context.Background(), h.clock.Now())
		if err == nil || err.Error() != "start m1: boom\nstart o1: boom" {
			t.Fatalf("Tick = %v, want both start errors", err)
		}
		for _, id := range []string{"m1", "o1"} {
			wantState(t, h.get(t, id), store.BuildQueued, "start failed: boom")
		}
	})
}

func TestARowWhoseSHAChangedWhileReadingChecksWaits(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.passChecks(shaA)
		h.passChecks(shaB)
		h.submit(t, push("p1", "main", shaA))
		// At the max wait, a newer head is due at once.
		h.clock.Advance(maxWait)
		h.heads.OnChecks = func(string, string) {
			h.heads.OnChecks = nil
			h.submit(t, push("p2", "main", shaB))
		}
		h.tick(t)
		got := h.get(t, "p1")
		wantState(t, got, store.BuildWaiting, buildqueue.ReasonChecksUnread)
		if got.SHA != shaB || len(h.runner.Started) != 0 {
			t.Fatalf("sha %s, started %v; want shaB not started", got.SHA, h.runner.StartedIDs())
		}
		h.tick(t)
		if got := h.get(t, "p1"); got.State != store.BuildRunning || got.SHA != shaB {
			t.Fatalf("next tick: %s at %s, want running shaB", got.State, got.SHA)
		}
	})
}
