package buildtask

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/kelos"
)

// ResultKey is the Task result the runner writes its result JSON to
// (image_build.py emit_outputs; status.results.result).
const ResultKey = "result"

// Reasons a build's Task ends with, besides the runner's.
const (
	ReasonNoResult = "no result"
	ReasonDeadline = "deadline"
	// reasonFailed is a failure the runner gave no error for.
	reasonFailed = "the runner failed"
)

// maxReasonBytes caps the part of the runner's error kept as the reason;
// a cut reason ends with an ellipsis, up to 3 bytes more.
const maxReasonBytes = 500

// runnerStatuses maps the runner's result statuses (image_build.py) to
// the scheduler's.
var runnerStatuses = map[string]buildqueue.Status{
	"succeeded":       buildqueue.StatusSucceeded,
	"already-pinned":  buildqueue.StatusSucceeded,
	"superseded":      buildqueue.StatusSuperseded,
	"deferred":        buildqueue.StatusDeferred,
	"failed":          buildqueue.StatusFailed,
	"retry-exhausted": buildqueue.StatusFailed,
}

// runnerRunning is the status of a result written before the runner's
// end: an ended Task still saying it means the runner died.
const runnerRunning = "running"

// runnerResult is the part of the runner's result JSON Gordon reads; the
// whole object (sha, reference, pinPullRequest, the log tail, ...) is
// kept as the build's result.
type runnerResult struct {
	Status string `json:"status"`
	Step   string `json:"step"`
	Error  string `json:"error"`
	Reason string `json:"reason"`
}

// runnerFailure is the runner's machine-readable failure classification
// (image_build.py finish): failureClass names a transient cause,
// retryAfterSeconds the delay before a retry may work, in whole seconds.
// Each is read on its own and dropped when malformed, so a bad one never
// costs the rest of the result.
type runnerFailure struct {
	FailureClass      json.RawMessage `json:"failureClass"`
	RetryAfterSeconds json.RawMessage `json:"retryAfterSeconds"`
}

// maxRetryAfterSeconds is the largest retryAfterSeconds a time.Duration
// holds; a larger one is malformed.
const maxRetryAfterSeconds = math.MaxInt64 / int64(time.Second)

// ParseResult reads the result of an ended Task as image_build_cli.py's
// task_result does: the JSON object in status.results.result. A Task
// with no result, one that is no JSON object or has no status, or one
// still saying running (the runner died before writing its end) is
// failed with ReasonNoResult; an unknown status is failed naming it.
func ParseResult(t kelos.Task) buildqueue.Result {
	out := buildqueue.Result{TaskName: t.Metadata.Name}
	var raw string
	if t.Status != nil {
		raw = t.Status.Results[ResultKey]
	}
	var r runnerResult
	if raw == "" || json.Unmarshal([]byte(raw), &r) != nil || r.Status == "" {
		out.Status, out.Reason = buildqueue.StatusFailed, ReasonNoResult
		return out
	}
	out.Detail = json.RawMessage(raw)
	status, ok := runnerStatuses[r.Status]
	switch {
	case r.Status == runnerRunning:
		out.Status, out.Reason = buildqueue.StatusFailed, ReasonNoResult
	case !ok:
		out.Status, out.Reason = buildqueue.StatusFailed, fmt.Sprintf("unknown result status %q", r.Status)
	case status == buildqueue.StatusFailed:
		out.Status, out.Reason = status, failureReason(r)
		out.FailureClass, out.RetryAfter = parseFailure(raw)
	default:
		out.Status, out.Reason = status, truncate(r.Reason)
	}
	return out
}

// parseFailure reads a failed result's failureClass (empty unless a
// JSON string) and retryAfterSeconds (nil unless a JSON integer from 0 to
// maxRetryAfterSeconds, written without a fraction or an exponent).
func parseFailure(raw string) (string, *time.Duration) {
	var f runnerFailure
	if json.Unmarshal([]byte(raw), &f) != nil {
		return "", nil
	}
	var class string
	if json.Unmarshal(f.FailureClass, &class) != nil {
		class = ""
	}
	return class, retryAfter(f.RetryAfterSeconds)
}

func retryAfter(raw json.RawMessage) *time.Duration {
	n, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil || n < 0 || n > maxRetryAfterSeconds {
		return nil
	}
	d := time.Duration(n) * time.Second
	return &d
}

// failureReason is "<step>: <error>", the error alone without a step;
// the runner's reason, then reasonFailed, without an error.
func failureReason(r runnerResult) string {
	msg := r.Error
	if msg == "" {
		msg = r.Reason
	}
	if msg == "" {
		msg = reasonFailed
	}
	if r.Step != "" {
		msg = r.Step + ": " + msg
	}
	return truncate(msg)
}

// truncate returns s when it fits maxReasonBytes, else its first
// maxReasonBytes at most, cut on a rune boundary, followed by "…".
func truncate(s string) string {
	if len(s) <= maxReasonBytes {
		return s
	}
	end := maxReasonBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end] + "…"
}
