package buildqueue

import "time"

// FailureRegistryRateLimited is the runner's failureClass for a registry
// that refused a manifest check with 429; its RetryAfter is the
// registry's Retry-After.
const FailureRegistryRateLimited = "registry-rate-limited"

// FailureGitHubRateLimited is the runner's failureClass for a GitHub call
// (usually at promote) refused by the App installation's rate limit; its
// RetryAfter is the time left until the limit resets.
const FailureGitHubRateLimited = "github-rate-limited"

// FailureGitHubUnreachable is the runner's failureClass for GitHub not
// answering (a DNS or network outage), with no RetryAfter.
const FailureGitHubUnreachable = "github-unreachable"

// Transient reports whether class names a transient cause, one a later
// attempt may not meet: the only failures a manual build is retried on.
func Transient(class string) bool {
	switch class {
	case FailureRegistryRateLimited, FailureGitHubRateLimited, FailureGitHubUnreachable:
		return true
	}
	return false
}

// MaxGitHubRateLimitDelay bounds the wait a github-rate-limited failure's
// RetryAfter asks for, in place of Backoff.Max when Max is shorter: a
// primary limit resets at most an hour after its window opened, and a
// retry before the reset fails again. The extra minutes absorb clock skew.
const MaxGitHubRateLimitDelay = time.Hour + 5*time.Minute

// The default Backoff: a failed first attempt waits a minute, each later
// one twice the one before, never more than half an hour.
const (
	DefaultRetryBaseDelay = time.Minute
	DefaultRetryMaxDelay  = 30 * time.Minute
)

// DefaultBackoff is the Backoff of a Scheduler made without WithBackoff.
var DefaultBackoff = Backoff{Base: DefaultRetryBaseDelay, Max: DefaultRetryMaxDelay}

// Backoff is how long a failed build waits before its next attempt
// (every failed branch-head build, a manual one on a Transient failure):
// Base after attempt 1, doubled for each later attempt, capped at Max,
// unless a rate limit's RetryAfter asks for longer (see Delay).
type Backoff struct {
	Base, Max time.Duration
}

// Delay is the wait before the attempt after failed attempt attempt (1 or
// more): the exponential delay, capped at Max, lengthened by result's
// RetryAfter when result is a rate limit and RetryAfter is longer. A
// registry rate limit's RetryAfter is capped at Max; a GitHub rate
// limit's at the longer of Max and MaxGitHubRateLimitDelay, since its
// reset is a fixed time and an earlier retry is wasted. A failure of any
// other class, or of none, waits the exponential delay alone, and so does
// a rate limit without a RetryAfter.
func (b Backoff) Delay(attempt int, result Result) time.Duration {
	d := b.exponential(attempt)
	limit, ok := b.retryAfterCap(result.FailureClass)
	if ok && result.RetryAfter != nil && *result.RetryAfter > d {
		d = min(*result.RetryAfter, limit)
	}
	return d
}

// exponential is Base doubled for each attempt after the first, capped at
// Max.
func (b Backoff) exponential(attempt int) time.Duration {
	d := b.Base
	for i := 1; i < attempt && d < b.Max; i++ {
		if d > b.Max/2 {
			d = b.Max // doubling would pass Max, or overflow
		} else {
			d *= 2
		}
	}
	return min(d, b.Max)
}

// retryAfterCap is the longest RetryAfter a failure of class may wait;
// false when the class's RetryAfter is ignored.
func (b Backoff) retryAfterCap(class string) (time.Duration, bool) {
	switch class {
	case FailureRegistryRateLimited:
		return b.Max, true
	case FailureGitHubRateLimited:
		return max(b.Max, MaxGitHubRateLimitDelay), true
	}
	return 0, false
}

// Option configures New.
type Option func(*Scheduler)

// WithBackoff sets the retry Backoff (DefaultBackoff without it): Base
// and Max positive, Max not below Base (config.Load checks them).
func WithBackoff(b Backoff) Option {
	return func(s *Scheduler) { s.backoff = b }
}

// DefaultMaxRunning is how many builds run at once, across every key, in a
// Scheduler made without WithMaxRunning.
const DefaultMaxRunning = 3

// WithMaxRunning sets how many builds may run at once across every key
// (DefaultMaxRunning without it): n positive (config.Load checks it). A
// lower n does not stop builds already running; it starts no new one
// until fewer than n run.
func WithMaxRunning(n int) Option {
	return func(s *Scheduler) { s.maxRunning = n }
}

// Lease is the worker lease a tick claims under: Owner names the worker
// holding it (the worker id), TTL how long each tick takes it for.
type Lease struct {
	Owner string
	TTL   time.Duration
}

// The Lease of a Scheduler made without WithLease.
const (
	DefaultLeaseOwner = "gordon-worker"
	DefaultLeaseTTL   = 2 * time.Minute
)

// WithLease sets the worker lease a tick claims under (DefaultLeaseOwner
// for DefaultLeaseTTL without it): each tick renews it, so it stays with
// one worker while that worker ticks more often than TTL.
func WithLease(l Lease) Option {
	return func(s *Scheduler) { s.lease = l }
}
