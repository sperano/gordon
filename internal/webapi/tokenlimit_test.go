package webapi

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/intake"
)

// errSQL is a database failure whose text must never reach a client.
var errSQL = errors.New("pq: relation api_tokens: connection reset")

const badBearer = "Authorization: Bearer gordon_pat_short"

func TestRepeatedFailuresBlockTheSourceForTheWindow(t *testing.T) {
	s := &graphtest.Store{}
	a, secret, c := tokenAPI(t, s, nil)
	h := a.TokenHandler()
	for i := range MaxAuthFailures {
		if rec := call(h, http.MethodPost, PathGraphQL, query("{ projects }"), badBearer); rec.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d = %d, want 401", i+1, rec.Code)
		}
	}
	c.t = c.t.Add(20 * time.Second)
	reads := s.Reads["AuthenticateAPIToken"]
	rec := call(h, http.MethodPost, PathGraphQL, query("{ projects }"), bearerOf(secret))
	wantRefusal(t, rec, http.StatusTooManyRequests, ErrTooMany)
	if got := rec.Header().Get("Retry-After"); got != "40" {
		t.Errorf("Retry-After %q, want 40", got)
	}
	if s.Reads["AuthenticateAPIToken"] != reads {
		t.Error("a blocked source's token was looked up")
	}
	other := callAt("198.51.100.7:1", h, bearerOf(secret))
	if other.Code != http.StatusOK {
		t.Errorf("another source = %d, want 200", other.Code)
	}
	c.t = c.t.Add(40 * time.Second)
	if rec := call(h, http.MethodPost, PathGraphQL, query("{ projects }"), bearerOf(secret)); rec.Code != http.StatusOK {
		t.Fatalf("after the window = %d, want 200", rec.Code)
	}
}

func TestFailuresBehindTheGatewayAreChargedToTheClient(t *testing.T) {
	s := &graphtest.Store{}
	a, secret, _ := tokenAPI(t, s, nil)
	proxies, err := intake.ParseProxies("10.42.0.0/16")
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.Proxies = proxies
	h := a.TokenHandler()
	for range MaxAuthFailures {
		callAt("10.42.1.5:1", h, badBearer, "X-Forwarded-For: 203.0.113.9")
	}
	if rec := callAt("10.42.1.5:1", h, bearerOf(secret), "X-Forwarded-For: 203.0.113.9"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("the failing client = %d, want 429", rec.Code)
	}
	if rec := callAt("10.42.1.5:1", h, bearerOf(secret), "X-Forwarded-For: 203.0.113.10"); rec.Code != http.StatusOK {
		t.Fatalf("another client through the same proxy = %d, want 200", rec.Code)
	}
}

func TestFailureLogsAreBoundedAndHoldNoToken(t *testing.T) {
	s := &graphtest.Store{}
	var log bytes.Buffer
	a, secret, c := tokenAPI(t, s, &log)
	h := a.TokenHandler()
	revoked := addToken(t, s, owner, "revoked")
	if _, err := s.RevokeAPIToken(t.Context(), owner, 3); err != nil {
		t.Fatal(err)
	}
	callAt("192.0.2.1:1", h, bearerOf(revoked))
	if got := log.String(); !strings.Contains(got, "reason=\"revoked token\"") || !strings.Contains(got, "token_id=3") ||
		!strings.Contains(got, "source=192.0.2.1") {
		t.Fatalf("log %q, want the reason, the token's id and the source", got)
	}
	for i := range 3 * maxFailureLogs {
		callAt(fmt.Sprintf("192.0.2.%d:1", 2+i), h, bearerOf(secret[:len(secret)-2]+"zz"))
	}
	if n := strings.Count(log.String(), "authentication failed"); n != maxFailureLogs {
		t.Fatalf("%d failures logged in a window, want %d", n, maxFailureLogs)
	}
	c.t = c.t.Add(AuthFailureWindow)
	callAt("192.0.2.200:1", h)
	got := log.String()
	if !strings.Contains(got, "count="+fmt.Sprint(2*maxFailureLogs+1)) {
		t.Fatalf("log %q, want the unlogged failures counted", got)
	}
	for _, leak := range []string{secret, revoked, secret[:len(secret)-2], "Bearer"} {
		if strings.Contains(got, leak) {
			t.Fatalf("the log holds %q", leak)
		}
	}
}

// fillFailureSources counts one failure for each of maxFailureSources
// sources ("0", "1", …), so the limiter has room for no other, then
// spends the overflow from sources it has no room for.
func fillFailureSources(l *failureLimiter) {
	for i := range maxFailureSources {
		l.fail(fmt.Sprint(i))
	}
	for i := range MaxAuthFailures {
		l.fail(fmt.Sprint("overflow ", i))
	}
}

func TestFailureSourcesAreBounded(t *testing.T) {
	c := &clock{t: stamp}
	l := newFailureLimiter(c.now)
	fillFailureSources(l)
	if len(l.counts) != maxFailureSources || l.overflow != MaxAuthFailures {
		t.Fatalf("%d sources counted, overflow %d; want %d and %d", len(l.counts), l.overflow,
			maxFailureSources, MaxAuthFailures)
	}
	if _, v := l.check("yet another"); v != verdictShared {
		t.Fatalf("a new source past the bound = %v, want verdictShared (looked up, refused only on a failure)", v)
	}
	if _, v := l.check("0"); v != verdictOpen {
		t.Fatalf("a counted source = %v, want verdictOpen: the overflow does not block it", v)
	}
	for range MaxAuthFailures {
		l.fail("0")
	}
	if _, v := l.check("0"); v != verdictBlocked {
		t.Fatalf("a counted source past its own budget = %v, want verdictBlocked", v)
	}
	c.t = c.t.Add(AuthFailureWindow)
	if _, v := l.check("yet another"); v != verdictOpen || len(l.counts) != 0 || l.overflow != 0 {
		t.Fatalf("next window = %v, %d sources, overflow %d; want all open again", v, len(l.counts), l.overflow)
	}
}

// TestOthersFailuresNeverRefuseAValidToken: with every source slot and
// the shared overflow spent by other clients, a new client's valid token
// is still served; an invalid one from it is refused (429).
func TestOthersFailuresNeverRefuseAValidToken(t *testing.T) {
	s := &graphtest.Store{}
	a, secret, _ := tokenAPI(t, s, nil)
	fillFailureSources(a.failures)
	h := a.TokenHandler()
	const newcomer = "203.0.113.50:1"
	reads := s.Reads["AuthenticateAPIToken"]
	if rec := callAt(newcomer, h, bearerOf(secret)); rec.Code != http.StatusOK {
		t.Fatalf("a valid token while the limiter is full = %d %q, want 200", rec.Code, rec.Body.String())
	}
	if s.Reads["AuthenticateAPIToken"] != reads+1 {
		t.Fatal("the newcomer's token was not looked up")
	}
	unknown := bearerOf(secret[:len(secret)-2] + "zz")
	rec := callAt(newcomer, h, unknown)
	wantRefusal(t, rec, http.StatusTooManyRequests, ErrTooMany)
	if rec.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After on the refusal")
	}
	if len(a.failures.counts) != maxFailureSources {
		t.Fatalf("%d sources counted, want the bound %d", len(a.failures.counts), maxFailureSources)
	}
}

func TestIPv6FailuresAreCountedByTheirSlash64(t *testing.T) {
	s := &graphtest.Store{}
	a, secret, _ := tokenAPI(t, s, nil)
	h := a.TokenHandler()
	for i := range MaxAuthFailures {
		callAt(fmt.Sprintf("[2001:db8:0:7::%x]:1", i+1), h, badBearer)
	}
	if rec := callAt("[2001:db8:0:7:ffff::1]:1", h, bearerOf(secret)); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("another address of the same /64 = %d, want 429", rec.Code)
	}
	if rec := callAt("[2001:db8:0:8::1]:1", h, bearerOf(secret)); rec.Code != http.StatusOK {
		t.Fatalf("another /64 = %d, want 200", rec.Code)
	}
}

func TestFailureSourceKeys(t *testing.T) {
	for peer, want := range map[string]string{
		"192.0.2.1":            "192.0.2.1",
		"::ffff:192.0.2.1":     "192.0.2.1",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64",
		"2001:db8:1:2::9":      "2001:db8:1:2::/64",
		"fe80::1%eth0":         "fe80::/64",
		"not an address":       "not an address",
		"":                     "",
	} {
		if got := failureSource(peer); got != want {
			t.Errorf("failureSource(%q) = %q, want %q", peer, got, want)
		}
	}
}

func TestRetryAfterRoundsUp(t *testing.T) {
	for wait, want := range map[time.Duration]string{0: "1", time.Millisecond: "1", time.Second: "1",
		1500 * time.Millisecond: "2", time.Minute: "60"} {
		if got := retryAfter(wait); got != want {
			t.Errorf("retryAfter(%v) = %q, want %q", wait, got, want)
		}
	}
}
