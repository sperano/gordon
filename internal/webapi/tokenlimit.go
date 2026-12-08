package webapi

import (
	"net/http"
	"net/netip"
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
	// from any more sources share one count, the overflow, which never
	// refuses a valid token (verdictShared).
	maxFailureSources = 1024
	// maxFailureLogs bounds the failures logged in a window, every
	// source together; the rest are counted and summed up once the
	// window ends.
	maxFailureLogs = 20
	// ipv6SourceBits is the prefix an IPv6 client's failures are counted
	// by: one host usually holds a whole /64, so counting its addresses
	// one by one would give it 2^64 budgets.
	ipv6SourceBits = 64
	// maxAuthentications bounds the token lookups in flight, every
	// source together: a source's budget is read before its lookup, so
	// without it a burst of concurrent bad tokens would all pass the
	// read before any failure is counted.
	maxAuthentications = 8
	// authTimeout bounds one request's token lookup, so a stalled
	// database cannot keep an authentication slot until the client gives
	// up.
	authTimeout = 5 * time.Second
)

// verdict is what a source's failures in the current window allow.
type verdict int

const (
	// verdictOpen: the token is looked up.
	verdictOpen verdict = iota
	// verdictShared: the source is not counted on its own and the
	// overflow is spent. Other sources' failures never refuse a valid
	// token, so its token is still looked up; a failure is refused as
	// a blocked source's is.
	verdictShared
	// verdictBlocked: the source spent its own failures; refused before
	// the lookup.
	verdictBlocked
)

// failureSource is the key peer's failures are counted under: an IPv4
// address as it is, an IPv6 one by its /64 (ipv6SourceBits); anything
// else (not an address) as it is.
func failureSource(peer string) string {
	addr, err := netip.ParseAddr(peer)
	if err != nil {
		return peer
	}
	addr = addr.WithZone("").Unmap()
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, ipv6SourceBits).Masked().String()
}

// failureLimiter counts failed authentications per source in fixed
// windows: at most maxFailureSources sources on their own, the rest in
// one overflow count. Its clock is injected, so tests need none.
type failureLimiter struct {
	mu  sync.Mutex
	now func() time.Time
	// start is the current window's.
	start  time.Time
	counts map[string]int
	// overflow counts the failures of the sources counts had no room
	// for.
	overflow   int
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
	l.start, l.counts, l.overflow, l.logged, l.suppressed = now, map[string]int{}, 0, 0, 0
}

// counted reports whether source's failures are counted on their own:
// it has a count, or there is room for one. Call it locked.
func (l *failureLimiter) counted(source string) bool {
	_, ok := l.counts[source]
	return ok || len(l.counts) < maxFailureSources
}

// check is what source's failures allow in the current window, and,
// unless verdictOpen, how long until the window ends.
func (l *failureLimiter) check(source string) (time.Duration, verdict) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	wait := AuthFailureWindow - l.now().Sub(l.start)
	switch {
	case l.counted(source) && l.counts[source] >= MaxAuthFailures:
		return wait, verdictBlocked
	case !l.counted(source) && l.overflow >= MaxAuthFailures:
		return wait, verdictShared
	}
	return 0, verdictOpen
}

// fail counts a failure of source: log is whether to log it (the
// window's log budget lasts), and suppressed how many failures ended
// windows did not log and no failure reported yet.
func (l *failureLimiter) fail(source string) (log bool, suppressed int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	suppressed, l.unreported = l.unreported, 0
	if l.counted(source) {
		l.counts[source]++
	} else {
		l.overflow++
	}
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

// tooMany refuses a source over its failure budget: 429, retry after
// wait.
func tooMany(w http.ResponseWriter, wait time.Duration) {
	w.Header().Set("Retry-After", retryAfter(wait))
	writeError(w, http.StatusTooManyRequests, ErrTooMany)
}

// retryAfter is wait as a Retry-After value: whole seconds, at least one.
func retryAfter(wait time.Duration) string {
	return strconv.Itoa(max(1, int((wait+time.Second-1)/time.Second)))
}
