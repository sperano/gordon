package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// fakeRateLimits serves readings as the store does (by resource, oldest
// first) and records the perResource it was asked.
type fakeRateLimits struct {
	readings []store.GitHubRateLimit
	err      error
	asked    int
}

func (f *fakeRateLimits) GitHubRateLimitHistory(_ context.Context, perResource int) ([]store.GitHubRateLimit, error) {
	f.asked = perResource
	return f.readings, f.err
}

var rateAt = time.Date(2026, 12, 11, 14, 0, 0, 0, time.UTC)

func reading(resource string, used int, resets, read time.Duration) store.GitHubRateLimit {
	const limit = 5000
	return store.GitHubRateLimit{Resource: resource, Limit: limit, Used: used, Remaining: limit - used,
		ResetsAt: rateAt.Add(resets), ReadAt: rateAt.Add(read)}
}

func withRateLimits(f *fixture, r *fakeRateLimits) *fixture {
	f.server.reads.RateLimits = r
	return f
}

func callRateLimits(t *testing.T, f *fixture, args string) RateLimits {
	t.Helper()
	r := f.call(ToolGitHubRateLimits, args)
	var out RateLimits
	if err := json.Unmarshal(r.StructuredContent, &out); r.IsError || err != nil {
		t.Fatalf("github_rate_limits %+v, %v", r, err)
	}
	return out
}

// TestGitHubRateLimitsAnswersEachResource: the latest reading of each
// resource, its history oldest first, and its burn rate over the current
// window only, rounded to a tenth; a lone reading has none.
func TestGitHubRateLimitsAnswersEachResource(t *testing.T) {
	core := []store.GitHubRateLimit{
		reading("core", 4900, 30*time.Minute, 0), // the previous window
		reading("core", 100, 90*time.Minute, 35*time.Minute),
		reading("core", 433, 90*time.Minute, 50*time.Minute),
	}
	graphql := reading("graphql", 10, 60*time.Minute, 50*time.Minute)
	fake := &fakeRateLimits{readings: append(core, graphql)}
	got := callRateLimits(t, withRateLimits(newFixture(t), fake), `{}`)
	asReading := func(l store.GitHubRateLimit) RateLimitReading {
		return RateLimitReading{Limit: 5000, Used: l.Used, Remaining: 5000 - l.Used, ResetsAt: l.ResetsAt, ReadAt: l.ReadAt}
	}
	rate := 22.2 // (433-100) over 15 minutes
	want := RateLimits{Note: rateLimitAttribution, Resources: []RateLimitResource{
		{Resource: "core", RateLimitReading: asReading(core[2]), UsedPerMinute: &rate,
			History: []RateLimitReading{asReading(core[0]), asReading(core[1]), asReading(core[2])}},
		{Resource: "graphql", RateLimitReading: asReading(graphql), History: []RateLimitReading{asReading(graphql)}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("github_rate_limits = %+v, want %+v", got, want)
	}
	if fake.asked != RateLimitHistory {
		t.Fatalf("asked %d readings per resource, want %d", fake.asked, RateLimitHistory)
	}
}

// TestGitHubRateLimitsWithoutAReading: no stored reading answers an
// empty list and says why.
func TestGitHubRateLimitsWithoutAReading(t *testing.T) {
	f := withRateLimits(newFixture(t), &fakeRateLimits{})
	r := f.call(ToolGitHubRateLimits, `null`)
	want := `{"resources":[],"note":` + marshal(rateLimitsEmpty+rateLimitAttribution) + `}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("github_rate_limits = %s, want %s", r.StructuredContent, want)
	}
	if f.observed[0] != "github_rate_limits/ok" {
		t.Fatalf("observed %v", f.observed)
	}
}

// TestUsedPerMinuteRoundsToATenth: a rate that does not end at the
// tenth is rounded, not truncated or left as is, and a rate exactly half
// way between two tenths is rounded half away from zero, not to even.
func TestUsedPerMinuteRoundsToATenth(t *testing.T) {
	for _, c := range []struct {
		used    int
		minutes time.Duration
		want    float64
	}{
		{10, 3, 3.3}, {1, 3, 0.3}, {2, 3, 0.7},
		// 0.05 and 0.25 per minute: half to even would give 0 and 0.2.
		{1, 20, 0.1}, {5, 20, 0.3},
	} {
		h := []RateLimitReading{{Used: 0, ResetsAt: rateAt, ReadAt: rateAt},
			{Used: c.used, ResetsAt: rateAt, ReadAt: rateAt.Add(c.minutes * time.Minute)}}
		got := usedPerMinute(h)
		if got == nil {
			t.Errorf("%d over %d minutes: used_per_minute nil, want %v", c.used, c.minutes, c.want)
		} else if *got != c.want {
			t.Errorf("%d over %d minutes: used_per_minute %v, want %v", c.used, c.minutes, *got, c.want)
		}
	}
}

// TestGitHubRateLimitsWireJSON: the answer's exact keys, and a resource
// without a burn rate leaves used_per_minute out rather than null.
func TestGitHubRateLimitsWireJSON(t *testing.T) {
	f := withRateLimits(newFixture(t), &fakeRateLimits{readings: []store.GitHubRateLimit{
		reading("graphql", 10, time.Hour, 0)}})
	r := f.call(ToolGitHubRateLimits, `{}`)
	entry := `{"limit":5000,"used":10,"remaining":4990,"resets_at":"2026-12-11T15:00:00Z","read_at":"2026-12-11T14:00:00Z"`
	want := `{"resources":[{"resource":"graphql",` + entry[1:] + `,"history":[` + entry + `}]}],"note":` +
		marshal(rateLimitAttribution) + `}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("github_rate_limits = %s\nwant %s", r.StructuredContent, want)
	}
}

func TestUsedPerMinuteNeedsTwoReadTimesInTheWindow(t *testing.T) {
	sameTime := []RateLimitReading{{Used: 1, ResetsAt: rateAt, ReadAt: rateAt}, {Used: 5, ResetsAt: rateAt, ReadAt: rateAt}}
	newWindow := []RateLimitReading{{Used: 1, ResetsAt: rateAt, ReadAt: rateAt},
		{Used: 5, ResetsAt: rateAt.Add(time.Hour), ReadAt: rateAt.Add(time.Minute)}}
	for name, h := range map[string][]RateLimitReading{"same read time": sameTime, "new window": newWindow} {
		if got := usedPerMinute(h); got != nil {
			t.Errorf("%s: used_per_minute %v, want none", name, *got)
		}
	}
}

func TestGitHubRateLimitsFailures(t *testing.T) {
	for _, c := range []struct {
		name   string
		reader *fakeRateLimits
		msg    string
	}{
		{"no reader", nil, "rate limits unavailable here"},
		{"failed read", &fakeRateLimits{err: errors.New("db down")}, "rate limits unavailable, retry later"},
	} {
		f := newFixture(t)
		if c.reader != nil {
			withRateLimits(f, c.reader)
		}
		if msg := f.callError(ToolGitHubRateLimits, `{}`); msg != c.msg {
			t.Errorf("%s: %q, want %q", c.name, msg, c.msg)
		}
		if f.observed[0] != "github_rate_limits/unavailable" {
			t.Errorf("%s: observed %v", c.name, f.observed)
		}
	}
}

func TestGitHubRateLimitsTakesNoArgument(t *testing.T) {
	f := withRateLimits(newFixture(t), &fakeRateLimits{})
	a := f.rpc("tools/call", `{"name":"github_rate_limits","arguments":{"task_id":7}}`)
	if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != `invalid arguments: json: unknown field "task_id"` {
		t.Fatalf("%+v", a.Error)
	}
}

// TestGitHubRateLimitsForEveryToken: an ask token and the cluster
// triage's identity token read them too.
func TestGitHubRateLimitsForEveryToken(t *testing.T) {
	triage, _ := triageFixture(t)
	for name, f := range map[string]*fixture{"ask": newAskFixture(t), "triage": triage} {
		reads := &fakeRateLimits{readings: []store.GitHubRateLimit{reading("core", 1, time.Hour, 0)}}
		got := callRateLimits(t, withRateLimits(f, reads), `{}`)
		if len(got.Resources) != 1 || got.Resources[0].Resource != "core" || got.Resources[0].Used != 1 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
