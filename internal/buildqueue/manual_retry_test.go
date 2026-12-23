package buildqueue_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/store"
)

// appAttempts is image app's onPush maxAttempts in testCatalog.
const appAttempts = 2

// manualBackoff is the Backoff the manual retry tests run with.
var manualBackoff = buildqueue.WithBackoff(buildqueue.Backoff{Base: time.Minute, Max: 10 * time.Minute})

func TestAManualBuildIsRetriedOnATransientFailure(t *testing.T) {
	cases := []struct {
		name   string
		result buildqueue.Result
		wait   time.Duration
	}{
		{"registry rate limit, its delay", buildqueue.Result{Reason: "publication: 429",
			FailureClass: buildqueue.FailureRegistryRateLimited, RetryAfter: after(5 * time.Minute)}, 5 * time.Minute},
		{"GitHub rate limit, until the reset past the cap", buildqueue.Result{Reason: "promote: rate limited",
			FailureClass: buildqueue.FailureGitHubRateLimited, RetryAfter: after(50 * time.Minute)}, 50 * time.Minute},
		{"GitHub unreachable, the backoff", buildqueue.Result{Reason: "credentials: unreachable",
			FailureClass: buildqueue.FailureGitHubUnreachable}, time.Minute},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			eachStore(t, func(t *testing.T, h *harness) {
				h.running(t, "m1")
				h.fail(t, "m1", c.result)
				got := h.get(t, "m1")
				wantState(t, got, store.BuildQueued, "attempt 1 failed: "+c.result.Reason)
				if got.Ref != "main" || got.TaskName != "" || got.StartedAt != nil || got.Result != nil {
					t.Fatalf("m1 = ref %q task %q started %v result %s, want ref main and the attempt cleared",
						got.Ref, got.TaskName, got.StartedAt, got.Result)
				}
				h.wantRetryAt(t, "m1", 2, h.clock.Now().Add(c.wait))
			}, manualBackoff)
		})
	}
}

func TestManualRetriesStopAtTheImagesMaxAttempts(t *testing.T) {
	cases := []struct {
		name, image, env string
		attempts         int
	}{
		{"the catalogue default without onPush", "tool", "lab", buildcatalog.DefaultMaxAttempts},
		{"onPush maxAttempts", "app", "prod", appAttempts},
	}
	unreachable := buildqueue.Result{Reason: "credentials: unreachable",
		FailureClass: buildqueue.FailureGitHubUnreachable, Detail: json.RawMessage(`{"status":"failed"}`)}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			eachStore(t, func(t *testing.T, h *harness) {
				h.submit(t, manual("m1", c.image, c.env))
				h.tick(t)
				wait := time.Minute
				for attempt := 1; attempt < c.attempts; attempt++ {
					h.fail(t, "m1", unreachable)
					h.wantRetryAt(t, "m1", attempt+1, h.clock.Now().Add(wait))
					wait *= 2
				}
				h.fail(t, "m1", unreachable)
				got := h.get(t, "m1")
				wantState(t, got, store.BuildFailed, buildqueue.ReasonRetryExhausted)
				var result map[string]string
				if err := json.Unmarshal(got.Result, &result); err != nil || result["status"] != "failed" || len(result) != 1 {
					t.Fatalf("result = %s (%v), want the last attempt's", got.Result, err)
				}
				h.clock.Advance(time.Hour)
				h.tick(t)
				if started := h.runner.StartedIDs(); len(started) != c.attempts {
					t.Fatalf("started = %v, want %d attempts", started, c.attempts)
				}
			}, manualBackoff)
		})
	}
}

func TestAManualBuildIsNotRetriedOnAnUnclassifiedFailure(t *testing.T) {
	cases := []struct {
		name   string
		result buildqueue.Result
	}{
		{"no class", buildqueue.Result{Reason: "bake failed"}},
		{"an unknown class", buildqueue.Result{Reason: "bake failed", FailureClass: "registry-gone",
			RetryAfter: after(time.Minute)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			eachStore(t, func(t *testing.T, h *harness) {
				h.running(t, "m1")
				h.fail(t, "m1", c.result)
				got := h.get(t, "m1")
				wantState(t, got, store.BuildFailed, "bake failed")
				wantNil(t, "not_before", got.NotBefore)
				h.clock.Advance(time.Hour)
				h.tick(t)
				if started := h.runner.StartedIDs(); !slices.Equal(started, []string{"m1"}) {
					t.Fatalf("started = %v, want m1 once", started)
				}
			})
		})
	}
}
