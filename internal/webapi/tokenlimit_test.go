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

func TestFailureSourcesAreBounded(t *testing.T) {
	c := &clock{t: stamp}
	l := newFailureLimiter(c.now)
	for i := range maxFailureSources {
		l.fail(fmt.Sprint(i))
	}
	for range MaxAuthFailures {
		l.fail("one more")
	}
	if len(l.counts) != maxFailureSources+1 {
		t.Fatalf("%d sources counted, want %d and the overflow", len(l.counts), maxFailureSources)
	}
	if _, blocked := l.blocked("yet another"); !blocked {
		t.Fatal("a new source past the bound is not charged to the overflow")
	}
	if _, blocked := l.blocked("0"); blocked {
		t.Fatal("a counted source is blocked by the overflow")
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
