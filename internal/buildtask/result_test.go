package buildtask

import (
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/kelos"
)

// endedTask is a Task named name in phase with result as its
// status.results.result ("" for none).
func endedTask(name, phase, result string) kelos.Task {
	status := &kelos.Status{Phase: phase}
	if result != "" {
		status.Results = map[string]string{ResultKey: result, "status": "ignored"}
	}
	return kelos.Task{Metadata: kelos.Metadata{Name: name}, Status: status}
}

const succeededResult = `{"status":"succeeded","reason":"pinned","sha":"abc","reference":"r:1",` +
	`"immutableReference":"r@sha256:1","pinPullRequest":"https://github.com/o/r/pull/1","log":"done"}`

func TestParseResult(t *testing.T) {
	cases := map[string]struct {
		phase, raw string
		status     buildqueue.Status
		reason     string
		detail     bool
	}{
		"succeeded":         {kelos.PhaseSucceeded, succeededResult, buildqueue.StatusSucceeded, "pinned", true},
		"already pinned":    {kelos.PhaseSucceeded, `{"status":"already-pinned"}`, buildqueue.StatusSucceeded, "", true},
		"superseded":        {kelos.PhaseSucceeded, `{"status":"superseded","reason":"newer head"}`, buildqueue.StatusSuperseded, "newer head", true},
		"deferred":          {kelos.PhaseSucceeded, `{"status":"deferred","reason":"checks red"}`, buildqueue.StatusDeferred, "checks red", true},
		"failed":            {kelos.PhaseFailed, `{"status":"failed","step":"publish","error":"push refused","log":"x"}`, buildqueue.StatusFailed, "publish: push refused", true},
		"failed no step":    {kelos.PhaseFailed, `{"status":"failed","error":"boom"}`, buildqueue.StatusFailed, "boom", true},
		"failed reason":     {kelos.PhaseFailed, `{"status":"failed","step":"lock","reason":"held"}`, buildqueue.StatusFailed, "lock: held", true},
		"error over reason": {kelos.PhaseFailed, `{"status":"failed","step":"publish","error":"push refused","reason":"held"}`, buildqueue.StatusFailed, "publish: push refused", true},
		"failed bare":       {kelos.PhaseFailed, `{"status":"failed"}`, buildqueue.StatusFailed, "the runner failed", true},
		"retry exhausted":   {kelos.PhaseSucceeded, `{"status":"retry-exhausted","reason":"3 attempts"}`, buildqueue.StatusFailed, "3 attempts", true},
		"still running":     {kelos.PhaseFailed, `{"status":"running","step":"publish"}`, buildqueue.StatusFailed, ReasonNoResult, true},
		"unknown status":    {kelos.PhaseSucceeded, `{"status":"odd"}`, buildqueue.StatusFailed, `unknown result status "odd"`, true},
		"no result":         {kelos.PhaseFailed, "", buildqueue.StatusFailed, ReasonNoResult, false},
		"not JSON":          {kelos.PhaseFailed, "status: failed", buildqueue.StatusFailed, ReasonNoResult, false},
		"not an object":     {kelos.PhaseFailed, `["failed"]`, buildqueue.StatusFailed, ReasonNoResult, false},
		"null":              {kelos.PhaseFailed, `null`, buildqueue.StatusFailed, ReasonNoResult, false},
		"no status":         {kelos.PhaseSucceeded, `{"sha":"abc"}`, buildqueue.StatusFailed, ReasonNoResult, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := ParseResult(endedTask("task-1", c.phase, c.raw))
			if got.Status != c.status || got.Reason != c.reason || got.TaskName != "task-1" {
				t.Fatalf("ParseResult = %+v, want %s %q task-1", got, c.status, c.reason)
			}
			wantDetail := ""
			if c.detail {
				wantDetail = c.raw
			}
			if string(got.Detail) != wantDetail {
				t.Fatalf("Detail = %s, want %s", got.Detail, wantDetail)
			}
		})
	}
}

// TestParseResultOfATaskWithoutStatus: no status at all is no result.
func TestParseResultOfATaskWithoutStatus(t *testing.T) {
	got := ParseResult(kelos.Task{Metadata: kelos.Metadata{Name: "t"}})
	if got.Status != buildqueue.StatusFailed || got.Reason != ReasonNoResult || got.Detail != nil {
		t.Fatalf("ParseResult = %+v", got)
	}
}

func TestParseResultReadsTheFailureClassification(t *testing.T) {
	seconds := func(n int64) *time.Duration { d := time.Duration(n) * time.Second; return &d }
	const failed = `{"status":"failed","step":"publication","error":"429"`
	const limited = buildqueue.FailureRegistryRateLimited
	cases := map[string]struct {
		raw   string
		class string
		after *time.Duration
	}{
		"rate limited with a delay":  {failed + `,"failureClass":"registry-rate-limited","retryAfterSeconds":30}`, limited, seconds(30)},
		"zero delay":                 {failed + `,"failureClass":"registry-rate-limited","retryAfterSeconds":0}`, limited, seconds(0)},
		"largest delay":              {failed + `,"failureClass":"registry-rate-limited","retryAfterSeconds":9223372036}`, limited, seconds(maxRetryAfterSeconds)},
		"github rate limited":        {failed + `,"failureClass":"github-rate-limited","retryAfterSeconds":3000,"rateLimitResetAt":"2026-12-14T22:00:00Z"}`, buildqueue.FailureGitHubRateLimited, seconds(3000)},
		"rate limited without delay": {failed + `,"failureClass":"registry-rate-limited"}`, limited, nil},
		"github unreachable":         {failed + `,"failureClass":"github-unreachable"}`, buildqueue.FailureGitHubUnreachable, nil},
		"unclassified":               {failed + `}`, "", nil},
		"unknown class kept":         {failed + `,"failureClass":"registry-gone","retryAfterSeconds":5}`, "registry-gone", seconds(5)},
		"class not a string":         {failed + `,"failureClass":7,"retryAfterSeconds":5}`, "", seconds(5)},
		"class null":                 {failed + `,"failureClass":null}`, "", nil},
		"delay a string":             {failed + `,"failureClass":"registry-rate-limited","retryAfterSeconds":"30"}`, limited, nil},
		"delay negative":             {failed + `,"failureClass":"registry-rate-limited","retryAfterSeconds":-1}`, limited, nil},
		"delay fractional":           {failed + `,"failureClass":"registry-rate-limited","retryAfterSeconds":1.5}`, limited, nil},
		"delay exponent":             {failed + `,"failureClass":"registry-rate-limited","retryAfterSeconds":3e1}`, limited, nil},
		"delay past a Duration":      {failed + `,"failureClass":"registry-rate-limited","retryAfterSeconds":9223372037}`, limited, nil},
		"delay null":                 {failed + `,"failureClass":"registry-rate-limited","retryAfterSeconds":null}`, limited, nil},
		"not read on a success":      {`{"status":"succeeded","failureClass":"registry-rate-limited","retryAfterSeconds":30}`, "", nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := ParseResult(endedTask("t", kelos.PhaseFailed, c.raw))
			if got.FailureClass != c.class || !sameDuration(got.RetryAfter, c.after) {
				t.Fatalf("ParseResult = class %q after %v, want %q %v", got.FailureClass, got.RetryAfter, c.class, c.after)
			}
			if string(got.Detail) != c.raw {
				t.Fatalf("Detail = %s, want the whole result", got.Detail)
			}
		})
	}
}

func sameDuration(a, b *time.Duration) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

func TestParseResultTruncatesALongError(t *testing.T) {
	long := strings.Repeat("é", maxReasonBytes)
	got := ParseResult(endedTask("t", kelos.PhaseFailed, `{"status":"failed","error":"`+long+`"}`))
	want := strings.Repeat("é", maxReasonBytes/len("é")) + "…"
	if got.Reason != want {
		t.Fatalf("Reason = %q (%d bytes), want %d bytes", got.Reason, len(got.Reason), len(want))
	}
}

func TestTruncate(t *testing.T) {
	ascii := strings.Repeat("a", maxReasonBytes-1)
	cases := map[string]struct{ in, want string }{
		"exactly the cap":         {ascii + "b", ascii + "b"},
		"one byte over":           {ascii + "bc", ascii + "b…"},
		"cap inside a rune":       {ascii + "é", ascii + "…"},
		"cap after a 2-byte rune": {ascii[1:] + "éz", ascii[1:] + "é…"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := truncate(c.in); got != c.want {
				t.Fatalf("truncate = %q (%d bytes), want %d bytes", got, len(got), len(c.want))
			}
		})
	}
}
