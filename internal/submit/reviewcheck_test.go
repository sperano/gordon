package submit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// checkReads answers each head's check runs, or err, and records the
// reads.
type checkReads struct {
	runs  []event.CheckRun
	err   error
	reads []string
}

func (c *checkReads) CheckRuns(_ context.Context, repo, sha string) ([]event.CheckRun, error) {
	c.reads = append(c.reads, repo+"@"+sha)
	return c.runs, c.err
}

// reviewRun is an ended pr-challenger run on sperano/gordon#182.
var reviewRun = store.ObservedRun{Name: "grdn-7-review", Family: run.PRReview, Project: "gordon", PR: 182,
	HeadSHA: "abc123", Reviewer: "pr-challenger"}

// endReview runs the hook on r ended in phase, and returns the result
// counted (the one result counted once, "" for none) and the log lines.
func endReview(t *testing.T, gh CheckReader, r store.ObservedRun, phase string) (string, []map[string]any) {
	t.Helper()
	var logs bytes.Buffer
	m := metrics.New()
	h := &ReviewChecks{GitHub: gh, Projects: []profile.Project{{Name: "gordon", Repository: "sperano/gordon"}},
		Metrics: m, Log: logging.New(&logs, slog.LevelDebug)}
	if err := h.Finished(context.Background(), r, kelos.Task{Status: &kelos.Status{Phase: phase}}); err != nil {
		t.Fatalf("Finished = %v, want nil: the hook never fails the observation", err)
	}
	counted := ""
	for _, res := range CheckResults {
		switch testutil.ToFloat64(m.ReviewRunChecks.WithLabelValues(res)) {
		case 0:
		case 1:
			if counted != "" {
				t.Fatalf("counted %s and %s", counted, res)
			}
			counted = res
		default:
			t.Fatalf("counted %s more than once", res)
		}
	}
	var lines []map[string]any
	for _, l := range bytes.Split(bytes.TrimSpace(logs.Bytes()), []byte("\n")) {
		if len(l) == 0 {
			continue
		}
		var line map[string]any
		if err := json.Unmarshal(l, &line); err != nil {
			t.Fatal(err)
		}
		delete(line, "time")
		lines = append(lines, line)
	}
	return counted, lines
}

func TestReviewChecksCountACompletedCheckSilently(t *testing.T) {
	gh := &checkReads{runs: []event.CheckRun{{ID: 1, Name: "review/pr-challenger", Status: "in_progress"},
		{ID: 2, Name: "review/pr-challenger", Status: event.CheckRunCompleted},
		{ID: 3, Name: "review/idiomatic-go", Status: "in_progress"}}}
	counted, lines := endReview(t, gh, reviewRun, kelos.PhaseSucceeded)
	if counted != CheckCompleted || len(lines) != 0 {
		t.Fatalf("counted %q, logged %v; want completed (the latest run), nothing logged", counted, lines)
	}
	if want := []string{"sperano/gordon@abc123"}; len(gh.reads) != 1 || gh.reads[0] != want[0] {
		t.Errorf("reads %v, want %v", gh.reads, want)
	}
}

func TestReviewChecksLogAnUnfinishedCheck(t *testing.T) {
	gh := &checkReads{runs: []event.CheckRun{{ID: 2, Name: "review/pr-challenger", Status: event.CheckRunCompleted},
		{ID: 5, Name: "review/pr-challenger", Status: "in_progress"}}}
	counted, lines := endReview(t, gh, reviewRun, kelos.PhaseSucceeded)
	want := map[string]any{"level": "WARN", "msg": "review run ended with its check unfinished",
		"task": "grdn-7-review", "repository": "sperano/gordon", "pr": float64(182), "head_sha": "abc123",
		"phase": "Succeeded", "check": "review/pr-challenger", "check_status": "in_progress"}
	if counted != CheckUnfinished || len(lines) != 1 || !maps.Equal(lines[0], want) {
		t.Fatalf("counted %q, logged %v; want unfinished and %v", counted, lines, want)
	}
}

func TestReviewChecksLogAMissingCheck(t *testing.T) {
	gh := &checkReads{runs: []event.CheckRun{{ID: 3, Name: "review/idiomatic-go", Status: event.CheckRunCompleted}}}
	counted, lines := endReview(t, gh, reviewRun, kelos.PhaseFailed)
	want := map[string]any{"level": "WARN", "msg": "review run ended with its check unfinished",
		"task": "grdn-7-review", "repository": "sperano/gordon", "pr": float64(182), "head_sha": "abc123",
		"phase": "Failed", "check": "review/pr-challenger", "check_status": ""}
	if counted != CheckMissing || len(lines) != 1 || !maps.Equal(lines[0], want) {
		t.Fatalf("counted %q, logged %v; want missing and %v", counted, lines, want)
	}
}

func TestReviewChecksCountAnUnreadCheck(t *testing.T) {
	for _, c := range []struct {
		name string
		gh   CheckReader
		run  func(store.ObservedRun) store.ObservedRun
		want map[string]any
	}{
		{"a failed read", &checkReads{err: errors.New("rate limited")},
			func(r store.ObservedRun) store.ObservedRun { return r },
			map[string]any{"level": "WARN", "msg": "review check not read", "task": "grdn-7-review",
				"repository": "sperano/gordon", "error": "rate limited"}},
		{"no reader", nil, func(r store.ObservedRun) store.ObservedRun { return r },
			map[string]any{"level": "WARN", "msg": "review check not read", "task": "grdn-7-review",
				"project": "gordon"}},
		{"a project not configured", &checkReads{},
			func(r store.ObservedRun) store.ObservedRun { r.Project = "gone"; return r },
			map[string]any{"level": "WARN", "msg": "review check not read", "task": "grdn-7-review",
				"project": "gone"}},
	} {
		counted, lines := endReview(t, c.gh, c.run(reviewRun), kelos.PhaseSucceeded)
		if counted != CheckUnread || len(lines) != 1 || !maps.Equal(lines[0], c.want) {
			t.Errorf("%s: counted %q, logged %v; want error and %v", c.name, counted, lines, c.want)
		}
	}
}

func TestReviewChecksIgnoreOtherRuns(t *testing.T) {
	for _, r := range []store.ObservedRun{
		{Name: "grdn-7-impl", Family: run.TaskImplement, Project: "gordon", HeadSHA: "abc123", Reviewer: "x"},
		{Name: "grdn-7-review", Family: run.PRReview, Project: "gordon", HeadSHA: "abc123"},
		{Name: "grdn-7-review", Family: run.PRReview, Project: "gordon", Reviewer: "pr-challenger"},
	} {
		gh := &checkReads{}
		if counted, lines := endReview(t, gh, r, kelos.PhaseSucceeded); counted != "" || len(lines) != 0 ||
			len(gh.reads) != 0 {
			t.Errorf("run %+v: counted %q, logged %v, read %v; want nothing", r, counted, lines, gh.reads)
		}
	}
}
