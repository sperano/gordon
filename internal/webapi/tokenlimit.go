package webapi

import (
	"strconv"
	"sync"
	"time"
)

// Failed authentications on the token listener. A token carries 256
// random bits, so the limit is not what stops guessing: it bounds the
// database lookups and the log lines a misbehaving client causes.
const (
	// AuthFailureWindow is the fixed window failures are counted in;
	// every source's count starts again with the next window.
	AuthFailureWindow = time.Minute
	// MaxAuthFailures is how many failures a source may cause in a
	// window; past it, its requests answer 429 until the window ends,
	// a valid token's included, without a lookup.
	MaxAuthFailures = 10
	// maxFailureSources bounds the sources counted in a window; failures
	// from any more sources share one count.
	maxFailureSources = 1024
	// maxFailureLogs bounds the failures logged in a window, every
	// source together; the rest are counted and summed up once the
	// window ends.
	maxFailureLogs = 20
)

// overflowSource is the shared count of the sources past
// maxFailureSources.
const overflowSource = "(other sources)"

// failureLimiter counts failed authentications per source in fixed
// windows. Its clock is injected, so tests need none.
type failureLimiter struct {
	mu  sync.Mutex
	now func() time.Time
	// start is the current window's.
	start      time.Time
	counts     map[string]int
	logged     int
	suppressed int
	// unreported are the failures ended windows did not log, until a
	// failure reports them.
	unreported int
}

func newFailureLimiter(now func() time.Time) *failureLimiter {
	return &failureLimiter{now: now, counts: map[string]int{}}
}

// roll starts a new window when the current one has passed, keeping
// what the one that ended did not log. Call it locked.
func (l *failureLimiter) roll() {
	now := l.now()
	if !l.start.IsZero() && now.Sub(l.start) < AuthFailureWindow {
		return
	}
	l.unreported += l.suppressed
	l.start, l.counts, l.logged, l.suppressed = now, map[string]int{}, 0, 0
}

// key is source's count in the current window: overflowSource once the
// window counts maxFailureSources others. Call it locked.
func (l *failureLimiter) key(source string) string {
	if _, ok := l.counts[source]; ok || len(l.counts) < maxFailureSources {
		return source
	}
	return overflowSource
}

// blocked reports whether source used up its failures in the current
// window, and how long until the window ends.
func (l *failureLimiter) blocked(source string) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	if l.counts[l.key(source)] < MaxAuthFailures {
		return 0, false
	}
	return AuthFailureWindow - l.now().Sub(l.start), true
}

// fail counts a failure of source: log is whether to log it (the
// window's log budget lasts), and suppressed how many failures ended
// windows did not log and no failure reported yet.
func (l *failureLimiter) fail(source string) (log bool, suppressed int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	suppressed, l.unreported = l.unreported, 0
	l.counts[l.key(source)]++
	if l.logged >= maxFailureLogs {
		l.suppressed++
		return false, suppressed
	}
	l.logged++
	return true, suppressed
}

// failed counts a failed authentication of source and logs it within the
// budget: the reason, the source and the token's id when it was found,
// never the token or the Authorization header.
func (a *API) failed(source, reason string, tokenID int64) {
	log, suppressed := a.failures.fail(source)
	if suppressed > 0 {
		a.cfg.Log.Warn("API token authentication failures not logged", "count", suppressed,
			"window", AuthFailureWindow.String())
	}
	if !log {
		return
	}
	attrs := []any{"reason", reason, "source", source}
	if tokenID != 0 {
		attrs = append(attrs, "token_id", tokenID)
	}
	a.cfg.Log.Warn("API token authentication failed", attrs...)
}

// retryAfter is wait as a Retry-After value: whole seconds, at least one.
func retryAfter(wait time.Duration) string {
	return strconv.Itoa(max(1, int((wait+time.Second-1)/time.Second)))
}
