package usage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

// fakeProvider answers every request with header and body and status,
// or fails with err, recording the requests.
type fakeProvider struct {
	mu       sync.Mutex
	status   int
	header   http.Header
	body     string
	err      error
	requests []*http.Request
	bodies   []string
	// ctxErrs are the requests' context errors as they were sent.
	ctxErrs []error
	// A request with the Authorization held sends on entered, then waits
	// for release before it answers.
	held             string
	entered, release chan struct{}
}

// hold makes the requests of token wait for release.
func (f *fakeProvider) hold(token string) {
	f.held = "Bearer " + token
	f.entered, f.release = make(chan struct{}), make(chan struct{})
}

func (f *fakeProvider) RoundTrip(req *http.Request) (*http.Response, error) {
	if f.held != "" && req.Header.Get("Authorization") == f.held {
		f.entered <- struct{}{}
		<-f.release
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	body := ""
	if req.Body != nil {
		b, _ := io.ReadAll(req.Body)
		body = string(b)
	}
	f.requests = append(f.requests, req)
	f.bodies = append(f.bodies, body)
	f.ctxErrs = append(f.ctxErrs, req.Context().Err())
	if f.err != nil {
		return nil, f.err
	}
	h := f.header
	if h == nil {
		h = http.Header{}
	}
	return &http.Response{StatusCode: f.status, Status: http.StatusText(f.status), Header: h,
		Body: io.NopCloser(strings.NewReader(f.body)), Request: req}, nil
}

func (f *fakeProvider) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

// writeToken writes value as credential's key file under dir.
func writeToken(t *testing.T, dir, credential, key, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, credential), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, credential, key), []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

// claudeOK is a Claude answer with both windows.
func claudeOK() *fakeProvider {
	h := http.Header{}
	h.Set("anthropic-ratelimit-unified-status", "allowed")
	h.Set("anthropic-ratelimit-unified-5h-utilization", "0.12")
	h.Set("anthropic-ratelimit-unified-7d-utilization", "0.4")
	return &fakeProvider{status: http.StatusOK, header: h}
}

func newProber(t *testing.T, f *fakeProvider, now *time.Time) *Prober {
	t.Helper()
	return &Prober{Dir: t.TempDir(), Every: DefaultEvery, HTTP: &http.Client{Transport: f},
		Now: func() time.Time { return *now }}
}

func TestReadReusesAReadingYoungerThanEvery(t *testing.T) {
	now := testNow
	f := claudeOK()
	p := newProber(t, f, &now)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, "tok\n")
	want := &Report{State: OK, ReadAt: testNow, Windows: []Window{
		{Type: WindowFiveHour, UsedPercent: 12}, {Type: WindowWeekly, UsedPercent: 40}}}
	if got := p.Read(context.Background(), "claude-oauth", RunnerClaude); !reflect.DeepEqual(got, want) {
		t.Fatalf("Read = %+v, want %+v", got, want)
	}
	now = testNow.Add(DefaultEvery - time.Second)
	if got := p.Read(context.Background(), "claude-oauth", RunnerClaude); !reflect.DeepEqual(got, want) {
		t.Fatalf("second Read = %+v, want the first reading %+v", got, want)
	}
	if n := f.count(); n != 1 {
		t.Fatalf("%d requests within Every, want 1", n)
	}
	now = testNow.Add(DefaultEvery)
	if got := p.Read(context.Background(), "claude-oauth", RunnerClaude); !got.ReadAt.Equal(now) {
		t.Fatalf("Read at Every: ReadAt %s, want a new reading at %s", got.ReadAt, now)
	}
	if n := f.count(); n != 2 {
		t.Fatalf("%d requests once Every passed, want 2", n)
	}
}

func TestReadProbesAgainWhenTheTokenChanges(t *testing.T) {
	now := testNow
	f := claudeOK()
	p := newProber(t, f, &now)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, "primary")
	p.Read(context.Background(), "claude-oauth", RunnerClaude)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, "secondary")
	p.Read(context.Background(), "claude-oauth", RunnerClaude)
	if n := f.count(); n != 2 {
		t.Fatalf("%d requests, want 2 (one per token)", n)
	}
	if got := f.requests[1].Header.Get("Authorization"); got != "Bearer secondary" {
		t.Fatalf("second probe Authorization %q, want the new token", got)
	}
}

func TestReadCachesAFailureForEvery(t *testing.T) {
	now := testNow
	f := &fakeProvider{status: http.StatusUnauthorized}
	p := newProber(t, f, &now)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, "tok")
	want := "claude: HTTP Unauthorized"
	for range 2 {
		got := p.Read(context.Background(), "claude-oauth", RunnerClaude)
		if got.State != Failed || got.Err == nil || got.Err.Error() != want {
			t.Fatalf("Read = %+v, want ERROR %q", got, want)
		}
	}
	if n := f.count(); n != 1 {
		t.Fatalf("%d requests, want 1", n)
	}
}

func TestReadWithoutAProbeOrATokenIsNil(t *testing.T) {
	now := testNow
	f := claudeOK()
	p := newProber(t, f, &now)
	writeToken(t, p.Dir, "api-key", ClaudeTokenKey, "tok")
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, "tok")
	for _, c := range []struct{ credential, runner string }{
		{"api-key", "opencode"},
		{"missing", RunnerClaude},
		{"claude-oauth", RunnerCodex},
		{"", RunnerClaude},
		{"../" + filepath.Base(p.Dir) + "/claude-oauth", RunnerClaude},
		{".", RunnerClaude},
	} {
		if got := p.Read(context.Background(), c.credential, c.runner); got != nil {
			t.Errorf("Read(%q, %q) = %+v, want nil", c.credential, c.runner, got)
		}
	}
	if n := f.count(); n != 0 {
		t.Fatalf("%d requests, want none", n)
	}
}

func TestReadOfAnUnreadableTokenFails(t *testing.T) {
	now := testNow
	p := newProber(t, claudeOK(), &now)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, " \n")
	got := p.Read(context.Background(), "claude-oauth", RunnerClaude)
	want := "claude-oauth/" + ClaudeTokenKey + " is empty"
	if got.State != Failed || got.Err.Error() != want || !got.ReadAt.Equal(testNow) {
		t.Fatalf("Read = %+v, want ERROR %q at %s", got, want, testNow)
	}
	if err := os.Mkdir(filepath.Join(p.Dir, "codex-oauth"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(p.Dir, "codex-oauth", CodexAuthKey), 0o700); err != nil {
		t.Fatal(err)
	}
	got = p.Read(context.Background(), "codex-oauth", RunnerCodex)
	want = "codex-oauth/" + CodexAuthKey + ": is a directory"
	if got.State != Failed || got.Err.Error() != want || strings.Contains(got.Err.Error(), p.Dir) {
		t.Fatalf("Read of a directory = %+v, want ERROR %q, without the mount path", got, want)
	}
}

func TestReadAnswersAnEndedRequestAndKeepsTheProbe(t *testing.T) {
	now := testNow
	f := claudeOK()
	f.hold("tok")
	p := newProber(t, f, &now)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, "tok")
	writeToken(t, p.Dir, "claude-oauth-primary", ClaudeTokenKey, "tok")
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan *Report)
	go func() { got <- p.Read(ctx, "claude-oauth", RunnerClaude) }()
	<-f.entered
	cancel()
	want := &Report{State: Failed, ReadAt: testNow, Err: context.Canceled, Account: "primary"}
	if r := <-got; !reflect.DeepEqual(r, want) {
		t.Fatalf("Read of an ended request = %+v, want %+v", r, want)
	}
	close(f.release)
	if r := p.Read(context.Background(), "claude-oauth", RunnerClaude); r.State != OK || !r.ReadAt.Equal(testNow) || r.Account != "primary" {
		t.Fatalf("next Read = %+v, want the ended request's probe, OK at %s of primary", r, testNow)
	}
	if n := f.count(); n != 1 {
		t.Fatalf("%d requests, want 1", n)
	}
	if err := f.ctxErrs[0]; err != nil {
		t.Fatalf("the probe was sent with an ended context: %v", err)
	}
}

func TestReadOfAnAccountDoesNotWaitForAnotherAccountsProbe(t *testing.T) {
	now := testNow
	f := claudeOK()
	f.hold("slow")
	p := newProber(t, f, &now)
	writeToken(t, p.Dir, "claude-slow", ClaudeTokenKey, "slow")
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, "fast")
	slow := make(chan *Report)
	go func() { slow <- p.Read(context.Background(), "claude-slow", RunnerClaude) }()
	<-f.entered
	if r := p.Read(context.Background(), "claude-oauth", RunnerClaude); r.State != OK {
		t.Fatalf("Read during another account's probe = %+v, want OK", r)
	}
	close(f.release)
	if r := <-slow; r.State != OK {
		t.Fatalf("held account's Read = %+v, want OK", r)
	}
	if n := f.count(); n != 2 {
		t.Fatalf("%d requests, want 2 (one per account)", n)
	}
}

func TestConcurrentReadsOfAStaleAccountShareOneProbe(t *testing.T) {
	now := testNow
	f := claudeOK()
	f.hold("tok")
	p := newProber(t, f, &now)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, "tok")
	reads := make(chan *Report)
	go func() { reads <- p.Read(context.Background(), "claude-oauth", RunnerClaude) }()
	<-f.entered
	go func() { reads <- p.Read(context.Background(), "claude-oauth", RunnerClaude) }()
	for spins := 0; p.waiters("claude-oauth") != 2; spins++ {
		if spins == maxJoinSpins {
			t.Fatalf("second Read did not join the probe under way: %d waiters, want 2", p.waiters("claude-oauth"))
		}
		runtime.Gosched()
	}
	close(f.release)
	for range 2 {
		if r := <-reads; r.State != OK {
			t.Fatalf("Read = %+v, want OK", r)
		}
	}
	if n := f.count(); n != 1 {
		t.Fatalf("%d requests, want 1", n)
	}
}

// maxJoinSpins bounds the yields a test spends waiting for a read to join
// a probe, so a read that never joins fails the test instead of hanging it.
const maxJoinSpins = 1_000_000

// waiters is the number of reads on credential's probe under way, 0 for
// none.
func (p *Prober) waiters(credential string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c, ok := p.inflight[credential]; ok {
		return c.waiters
	}
	return 0
}

func TestATokenChangedDuringAProbeKeepsTheNewReading(t *testing.T) {
	now := testNow
	f := claudeOK()
	f.hold("old")
	p := newProber(t, f, &now)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, "old")
	old := make(chan *Report)
	go func() { old <- p.Read(context.Background(), "claude-oauth", RunnerClaude) }()
	<-f.entered
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, "new")
	p.Read(context.Background(), "claude-oauth", RunnerClaude)
	close(f.release)
	<-old
	p.Read(context.Background(), "claude-oauth", RunnerClaude)
	if n := f.count(); n != 2 {
		t.Fatalf("%d requests, want 2 (the old token's reading must not replace the new one's)", n)
	}
}

func TestReadOfATransportFailure(t *testing.T) {
	now := testNow
	p := newProber(t, &fakeProvider{err: errors.New("no route")}, &now)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, "tok")
	got := p.Read(context.Background(), "claude-oauth", RunnerClaude)
	if got.State != Failed || !strings.HasPrefix(got.Err.Error(), "claude: ") || !strings.HasSuffix(got.Err.Error(), ": no route") {
		t.Fatalf("Read = %+v, want ERROR claude: ...: no route", got)
	}
}

func TestStateOf(t *testing.T) {
	below := []Window{{UsedPercent: WarnPercent - 1}}
	at := []Window{{UsedPercent: 1}, {UsedPercent: WarnPercent}}
	for _, c := range []struct {
		name            string
		limited, warned bool
		windows         []Window
		want            State
	}{
		{"limited wins", true, true, below, Limited},
		{"warned", false, true, below, Warning},
		{"a window at the threshold", false, false, at, Warning},
		{"below the threshold", false, false, below, OK},
		{"no window", false, false, nil, OK},
	} {
		if got := stateOf(c.limited, c.warned, c.windows); got != c.want {
			t.Errorf("%s: stateOf = %s, want %s", c.name, got, c.want)
		}
	}
}
