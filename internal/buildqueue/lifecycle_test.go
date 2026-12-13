package buildqueue_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildqueue/buildqueuetest"
	"github.com/sperano/gordon/internal/store"
)

// running submits a manual build of tool and starts it.
func (h *harness) running(t *testing.T, id string) store.ImageBuild {
	t.Helper()
	h.submit(t, manual(id, "tool", "lab"))
	h.tick(t)
	b := h.get(t, id)
	wantState(t, b, store.BuildRunning, "")
	return b
}

// runningHead submits a push of app's main at sha and starts it.
func (h *harness) runningHead(t *testing.T, id, sha string) {
	t.Helper()
	h.passChecks(sha)
	h.submit(t, push(id, "main", sha))
	h.clock.Advance(quiet)
	h.tick(t)
	wantState(t, h.get(t, id), store.BuildRunning, "")
}

func TestCompletedRecordsTheEnd(t *testing.T) {
	for status, state := range map[buildqueue.Status]store.BuildState{
		buildqueue.StatusSucceeded: store.BuildSucceeded, buildqueue.StatusFailed: store.BuildFailed,
		buildqueue.StatusSuperseded: store.BuildSuperseded, buildqueue.StatusDeferred: store.BuildDeferred,
	} {
		t.Run(string(status), func(t *testing.T) {
			eachStore(t, func(t *testing.T, h *harness) {
				b := h.running(t, "m1")
				now := h.clock.Advance(time.Minute)
				detail := json.RawMessage(`{"status": "` + string(status) + `"}`)
				err := h.s.Completed(context.Background(), "m1",
					buildqueue.Result{Status: status, TaskName: b.TaskName, Reason: "why", Detail: detail})
				if err != nil {
					t.Fatal(err)
				}
				got := h.get(t, "m1")
				wantState(t, got, state, "why")
				wantTime(t, "finished_at", got.FinishedAt, now)
				if string(got.Result) != string(detail) || got.Attempt != 1 {
					t.Fatalf("result %s attempt %d, want %s and no retry", got.Result, got.Attempt, detail)
				}
			})
		})
	}
}

func TestCompletedRefuses(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		ctx := context.Background()
		h.running(t, "m1")
		h.submit(t, manual("m2", "tool", "lab"))
		err := h.s.Completed(ctx, "m1", buildqueue.Result{Status: "exploded"})
		if !errors.Is(err, buildqueue.ErrInvalidRequest) || err.Error() != `invalid build request m1: unknown result status "exploded"` {
			t.Fatalf("unknown status: %v", err)
		}
		wantErr(t, h.s.Completed(ctx, "nope", buildqueue.Result{Status: buildqueue.StatusSucceeded}), store.ErrBuildNotFound)
		wantErr(t, h.s.Completed(ctx, "m2", buildqueue.Result{Status: buildqueue.StatusSucceeded}), buildqueue.ErrNotRunning)
		stale := buildqueue.Result{Status: buildqueue.StatusFailed, TaskName: "img-m1-0"}
		wantErr(t, h.s.Completed(ctx, "m1", stale), buildqueue.ErrNotRunning)
		wantState(t, h.get(t, "m1"), store.BuildRunning, "")
	})
}

func TestCompletedOfAMergedIDIsRefused(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.runningHead(t, "p1", shaA)
		h.submit(t, push("p2", "main", shaB))
		h.submit(t, push("p3", "main", shaC))
		err := h.s.Completed(context.Background(), "p3", buildqueue.Result{Status: buildqueue.StatusSucceeded})
		wantErr(t, err, buildqueue.ErrNotRunning)
	})
}

func TestAFailedBranchHeadIsRetriedUntilMaxAttempts(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.runningHead(t, "p1", shaA)
		h.complete(t, "p1", buildqueue.StatusFailed, "bake failed")
		retry := h.get(t, "p1")
		wantState(t, retry, store.BuildQueued, "attempt 1 failed: bake failed")
		wantNil(t, "started_at", retry.StartedAt)
		wantTime(t, "not_before", retry.NotBefore, h.clock.Now().Add(buildqueue.DefaultRetryBaseDelay))
		if retry.Attempt != 2 || retry.TaskName != "" || retry.TaskUID != "" || retry.SHA != shaA {
			t.Fatalf("retry = %+v, want attempt 2 of %s, no task", retry, shaA)
		}
		h.clock.Advance(buildqueue.DefaultRetryBaseDelay)
		h.tick(t)
		again := h.get(t, "p1")
		if again.State != store.BuildRunning || again.TaskName != buildqueuetest.TaskName("p1", maxAttempts) ||
			again.TaskUID != buildqueuetest.TaskUID("p1", maxAttempts) {
			t.Fatalf("second attempt = %s %q uid %q", again.State, again.TaskName, again.TaskUID)
		}
		h.complete(t, "p1", buildqueue.StatusFailed, "bake failed")
		wantState(t, h.get(t, "p1"), store.BuildFailed, buildqueue.ReasonRetryExhausted)
		h.tick(t)
		if got := h.runner.StartedIDs(); !slices.Equal(got, []string{"p1", "p1"}) {
			t.Fatalf("started = %v, want two attempts", got)
		}
	})
}

func TestAFailedBranchHeadIsNotRetriedWhenANewerHeadIsPending(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.runningHead(t, "p1", shaA)
		h.passChecks(shaB)
		h.submit(t, push("p2", "main", shaB))
		h.complete(t, "p1", buildqueue.StatusFailed, "bake failed")
		got := h.get(t, "p1")
		wantState(t, got, store.BuildFailed, "bake failed")
		if got.Attempt != 1 {
			t.Fatalf("attempt = %d", got.Attempt)
		}
		h.clock.Advance(quiet)
		h.tick(t)
		wantState(t, h.get(t, "p2"), store.BuildRunning, "")
	})
}

func TestAFailedManualBuildIsNotRetried(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.running(t, "m1")
		h.complete(t, "m1", buildqueue.StatusFailed, "bake failed")
		wantState(t, h.get(t, "m1"), store.BuildFailed, "bake failed")
		h.tick(t)
		if got := h.runner.StartedIDs(); !slices.Equal(got, []string{"m1"}) {
			t.Fatalf("started = %v", got)
		}
	})
}

func TestRetriesOfAnImageGoneFromTheCatalogueUseTheDefault(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		for i, id := range []string{"g2", "g3"} {
			h.insert(t, store.ImageBuild{ID: id, Image: "gone" + id, Environment: "prod", Kind: store.BuildBranchHead,
				Ref: shaA, Branch: "main", SHA: shaA, State: store.BuildRunning, RequestedBy: "github",
				Source: store.BuildSourcePush, CreatedAt: t0, Attempt: i + 2, TaskName: "t-" + id})
			h.complete(t, id, buildqueue.StatusFailed, "x")
		}
		wantState(t, h.get(t, "g2"), store.BuildQueued, "attempt 2 failed: x")
		wantState(t, h.get(t, "g3"), store.BuildFailed, buildqueue.ReasonRetryExhausted)
	})
}

func TestRetriesOfAnImageWithoutOnPushUseTheDefault(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		for attempt := 1; attempt <= buildcatalog.DefaultMaxAttempts; attempt++ {
			if attempt == 1 {
				h.insert(t, store.ImageBuild{ID: "t1", Image: "tool", Environment: "lab", Kind: store.BuildBranchHead,
					Ref: shaA, Branch: "main", SHA: shaA, State: store.BuildRunning, RequestedBy: "github",
					Source: store.BuildSourcePush, CreatedAt: t0, Attempt: 1, TaskName: "t-t1"})
			} else {
				h.clock.Advance(buildqueue.DefaultRetryMaxDelay)
				h.tick(t)
			}
			h.complete(t, "t1", buildqueue.StatusFailed, "x")
		}
		got := h.get(t, "t1")
		wantState(t, got, store.BuildFailed, buildqueue.ReasonRetryExhausted)
		if got.Attempt != buildcatalog.DefaultMaxAttempts {
			t.Fatalf("attempt = %d, want %d", got.Attempt, buildcatalog.DefaultMaxAttempts)
		}
	})
}

func TestCancelAPendingBuild(t *testing.T) {
	for _, state := range []store.BuildState{store.BuildQueued, store.BuildWaiting} {
		t.Run(string(state), func(t *testing.T) {
			eachStore(t, func(t *testing.T, h *harness) {
				h.submit(t, push("p1", "main", shaA))
				if state == store.BuildWaiting {
					h.clock.Advance(quiet)
					h.tick(t)
				}
				if got := h.get(t, "p1").State; got != state {
					t.Fatalf("setup: state %s, want %s", got, state)
				}
				now := h.clock.Advance(time.Second)
				b, err := h.s.Cancel(context.Background(), "p1")
				if err != nil {
					t.Fatal(err)
				}
				wantState(t, b, store.BuildCancelled, buildqueue.ReasonCancelled)
				got := h.get(t, "p1")
				wantState(t, got, store.BuildCancelled, buildqueue.ReasonCancelled)
				wantTime(t, "finished_at", got.FinishedAt, now)
				if len(h.runner.Stopped) != 0 {
					t.Fatalf("stopped %v", h.runner.Stopped)
				}
			})
		})
	}
}

func TestCancelARunningBuildFreesTheKey(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		b := h.running(t, "m1")
		h.submit(t, manual("m2", "tool", "lab"))
		now := h.clock.Advance(time.Second)
		if _, err := h.s.Cancel(context.Background(), "m1"); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(h.runner.Stopped, []string{b.TaskName}) {
			t.Fatalf("stopped = %v, want [%s]", h.runner.Stopped, b.TaskName)
		}
		if want := []string{"m1/1"}; !slices.Equal(h.runner.StoppedAttempts(), want) {
			t.Fatalf("stopped attempts = %v, want %v", h.runner.StoppedAttempts(), want)
		}
		got := h.get(t, "m1")
		wantState(t, got, store.BuildCancelled, buildqueue.ReasonCancelled)
		wantTime(t, "finished_at", got.FinishedAt, now)
		h.tick(t)
		wantState(t, h.get(t, "m2"), store.BuildRunning, "")
	})
}

func TestCancelRefuses(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		ctx := context.Background()
		h.running(t, "m1")
		h.complete(t, "m1", buildqueue.StatusSucceeded, "")
		_, err := h.s.Cancel(ctx, "m1")
		if !errors.Is(err, buildqueue.ErrNotCancellable) || err.Error() != "build is finished, it cannot be cancelled: m1 is succeeded" {
			t.Fatalf("finished: %v", err)
		}
		_, err = h.s.Cancel(ctx, "nope")
		wantErr(t, err, store.ErrBuildNotFound)
	})
}

func TestCancelKeepsTheBuildRunningWhenStopFails(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		b := h.running(t, "m1")
		h.runner.StopErr = errors.New("forbidden")
		_, err := h.s.Cancel(context.Background(), "m1")
		if err == nil || err.Error() != "stop "+b.TaskName+": forbidden" {
			t.Fatalf("Cancel = %v", err)
		}
		wantState(t, h.get(t, "m1"), store.BuildRunning, "")
	})
}

func TestCancelByAMergedID(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.submit(t, push("p1", "main", shaA))
		h.submit(t, push("p2", "main", shaB))
		b, err := h.s.Cancel(context.Background(), "p2")
		if err != nil || b.ID != "p1" {
			t.Fatalf("Cancel(p2) = %s, %v; want p1 cancelled", b.ID, err)
		}
		wantState(t, h.get(t, "p1"), store.BuildCancelled, buildqueue.ReasonCancelled)
	})
}

func TestRecover(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		run := func(id, image, task, uid string) {
			h.insert(t, store.ImageBuild{ID: id, Image: image, Environment: "lab", Kind: store.BuildManual, Ref: "main",
				State: store.BuildRunning, RequestedBy: "eric", Source: store.BuildSourceAPI, CreatedAt: t0,
				StartedAt: &t0, TaskName: task, TaskUID: uid})
		}
		run("kept", "a", "task-kept", "uid-kept")
		run("stale", "f", "task-stale", "uid-earlier-attempt")
		run("lost", "b", "task-lost", "")
		run("renamed", "c", "task-renamed-1", "")
		run("unnamed", "d", "", "")
		run("uidless", "e", "task-uidless", "")
		run("uidkept", "g", "task-uidkept", "uid-x")
		h.submit(t, manual("queued", "tool", "lab"))
		now := h.clock.Advance(time.Minute)
		err := h.s.Recover(context.Background(), []buildqueue.TaskRef{
			{BuildID: "kept", TaskName: "task-kept", TaskUID: "uid-kept"},
			{BuildID: "stale", TaskName: "task-stale", TaskUID: "uid-stale"},
			{BuildID: "renamed", TaskName: "task-renamed-0"},
			{BuildID: "unnamed", TaskName: "task-unnamed", TaskUID: "uid-unnamed"},
			{BuildID: "uidless", TaskName: "task-uidless", TaskUID: "uid-uidless"},
			{BuildID: "uidkept", TaskName: "task-uidkept"},
		})
		if err != nil {
			t.Fatal(err)
		}
		kept := h.get(t, "kept")
		wantState(t, kept, store.BuildRunning, "")
		if kept.TaskUID != "uid-kept" {
			t.Fatalf("kept uid = %q, want uid-kept", kept.TaskUID)
		}
		if got := h.get(t, "stale"); got.State != store.BuildRunning || got.TaskUID != "uid-stale" {
			t.Fatalf("stale = %s uid %q, want running with its Task's UID", got.State, got.TaskUID)
		}
		for _, id := range []string{"lost", "renamed"} {
			got := h.get(t, id)
			wantState(t, got, store.BuildFailed, buildqueue.ReasonTaskLost)
			wantTime(t, "finished_at", got.FinishedAt, now)
		}
		if got := h.get(t, "unnamed"); got.State != store.BuildRunning || got.TaskName != "task-unnamed" ||
			got.TaskUID != "uid-unnamed" {
			t.Fatalf("unnamed = %s %q uid %q, want running and adopting its Task", got.State, got.TaskName, got.TaskUID)
		}
		if got := h.get(t, "uidless"); got.State != store.BuildRunning || got.TaskName != "task-uidless" ||
			got.TaskUID != "uid-uidless" {
			t.Fatalf("uidless = %s %q uid %q, want running and adopting its Task's UID", got.State, got.TaskName, got.TaskUID)
		}
		if got := h.get(t, "uidkept"); got.State != store.BuildRunning || got.TaskName != "task-uidkept" ||
			got.TaskUID != "uid-x" {
			t.Fatalf("uidkept = %s %q uid %q, want running, keeping its UID", got.State, got.TaskName, got.TaskUID)
		}
		wantState(t, h.get(t, "queued"), store.BuildQueued, "")
	})
}
