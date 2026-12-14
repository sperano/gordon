package buildqueue_test

import (
	"math"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildqueue"
)

func after(d time.Duration) *time.Duration { return &d }

func TestBackoffDelay(t *testing.T) {
	b := buildqueue.Backoff{Base: time.Minute, Max: 10 * time.Minute}
	limited := func(d *time.Duration) buildqueue.Result {
		return buildqueue.Result{FailureClass: buildqueue.FailureRegistryRateLimited, RetryAfter: d}
	}
	cases := []struct {
		name    string
		attempt int
		result  buildqueue.Result
		want    time.Duration
	}{
		{"first failure waits the base", 1, buildqueue.Result{}, time.Minute},
		{"second doubles", 2, buildqueue.Result{}, 2 * time.Minute},
		{"third doubles again", 3, buildqueue.Result{}, 4 * time.Minute},
		{"fourth doubles again", 4, buildqueue.Result{}, 8 * time.Minute},
		{"fifth is capped", 5, buildqueue.Result{}, 10 * time.Minute},
		{"a huge attempt stays capped", math.MaxInt, buildqueue.Result{}, 10 * time.Minute},
		{"a longer registry delay wins", 1, limited(after(3 * time.Minute)), 3 * time.Minute},
		{"a shorter registry delay keeps the backoff", 3, limited(after(30 * time.Second)), 4 * time.Minute},
		{"a zero registry delay keeps the backoff", 1, limited(after(0)), time.Minute},
		{"a registry delay past the cap is capped", 1, limited(after(time.Hour)), 10 * time.Minute},
		{"a rate limit without a delay waits the backoff", 2, limited(nil), 2 * time.Minute},
		{"another class's delay is ignored", 1,
			buildqueue.Result{FailureClass: "registry-unreachable", RetryAfter: after(5 * time.Minute)}, time.Minute},
		{"a delay without a class is ignored", 1, buildqueue.Result{RetryAfter: after(5 * time.Minute)}, time.Minute},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := b.Delay(c.attempt, c.result); got != c.want {
				t.Fatalf("Delay(%d) = %s, want %s", c.attempt, got, c.want)
			}
		})
	}
}

func TestBackoffDelayOfAGitHubRateLimit(t *testing.T) {
	b := buildqueue.Backoff{Base: time.Minute, Max: 30 * time.Minute}
	github := func(d *time.Duration) buildqueue.Result {
		return buildqueue.Result{FailureClass: buildqueue.FailureGitHubRateLimited, RetryAfter: d}
	}
	cases := []struct {
		name    string
		backoff buildqueue.Backoff
		attempt int
		result  buildqueue.Result
		want    time.Duration
	}{
		{"a delay past Max waits it", b, 1, github(after(50 * time.Minute)), 50 * time.Minute},
		{"a delay at the cap waits it", b, 1, github(after(65 * time.Minute)), 65 * time.Minute},
		{"a delay past the cap is capped", b, 1, github(after(3 * time.Hour)), 65 * time.Minute},
		{"a delay within Max waits it", b, 1, github(after(5 * time.Minute)), 5 * time.Minute},
		{"a shorter delay keeps the backoff", b, 4, github(after(time.Minute)), 8 * time.Minute},
		{"without a delay, the backoff alone", b, 3, github(nil), 4 * time.Minute},
		{"without a delay, the backoff stays capped at Max", b, 10, github(nil), 30 * time.Minute},
		{"a Max past the cap caps the delay instead",
			buildqueue.Backoff{Base: time.Minute, Max: 2 * time.Hour}, 1, github(after(3 * time.Hour)), 2 * time.Hour},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.backoff.Delay(c.attempt, c.result); got != c.want {
				t.Fatalf("Delay(%d) = %s, want %s", c.attempt, got, c.want)
			}
		})
	}
}

func TestMaxGitHubRateLimitDelay(t *testing.T) {
	if want := 65 * time.Minute; buildqueue.MaxGitHubRateLimitDelay != want {
		t.Fatalf("MaxGitHubRateLimitDelay = %s, want %s", buildqueue.MaxGitHubRateLimitDelay, want)
	}
}

func TestBackoffDelayNeverOverflowsNearTheLargestMax(t *testing.T) {
	b := buildqueue.Backoff{Base: math.MaxInt64/2 + 1, Max: math.MaxInt64}
	if got := b.Delay(2, buildqueue.Result{}); got != math.MaxInt64 {
		t.Fatalf("Delay = %d, want the max %d", got, int64(math.MaxInt64))
	}
}

func TestDefaultBackoff(t *testing.T) {
	want := buildqueue.Backoff{Base: time.Minute, Max: 30 * time.Minute}
	if buildqueue.DefaultBackoff != want {
		t.Fatalf("DefaultBackoff = %+v, want %+v", buildqueue.DefaultBackoff, want)
	}
}
