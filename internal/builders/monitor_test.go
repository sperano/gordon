package builders

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/sperano/gordon/internal/store"
)

var t0 = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

const (
	amd64Addr = "tcp://bk-amd64:1234"
	arm64Addr = "tcp://bk-arm64:1234"
)

var servers = map[string]string{"linux/arm64": arm64Addr, "linux/amd64": amd64Addr}

// clock is a fixed clock.
type clock struct{ now time.Time }

func (c clock) Now() time.Time { return c.now }

// result is a fake probe's answer.
type result struct {
	workers int
	err     error
}

// prober answers each address with its result; an address set to block
// waits for the probe's context to end and returns its error.
type prober struct {
	mu        sync.Mutex
	results   map[string]result
	block     map[string]bool
	deadlines map[string]time.Duration
}

func newProber() *prober {
	return &prober{results: map[string]result{
		amd64Addr: {workers: 1}, arm64Addr: {workers: 2},
	}, block: map[string]bool{}, deadlines: map[string]time.Duration{}}
}

func (p *prober) Probe(ctx context.Context, address string) (int, error) {
	p.mu.Lock()
	r, block := p.results[address], p.block[address]
	if d, ok := ctx.Deadline(); ok {
		p.deadlines[address] = time.Until(d)
	}
	p.mu.Unlock()
	if block {
		<-ctx.Done()
		return 0, ctx.Err()
	}
	return r.workers, r.err
}

// recorder records the rounds it is given and answers with changes, or
// err.
type recorder struct {
	rounds  [][]store.BuilderProbe
	changes []store.BuilderProbeChange
	err     error
}

func (r *recorder) RecordBuilderProbes(_ context.Context, probes []store.BuilderProbe) ([]store.BuilderProbeChange, error) {
	r.rounds = append(r.rounds, slices.SortedFunc(slices.Values(probes), func(a, b store.BuilderProbe) int {
		return strings.Compare(a.Platform, b.Platform)
	}))
	return r.changes, r.err
}

type harness struct {
	m        *Monitor
	prober   *prober
	recorder *recorder
	logs     *bytes.Buffer
}

func newHarness() *harness {
	h := &harness{prober: newProber(), recorder: &recorder{}, logs: &bytes.Buffer{}}
	h.m = NewMonitor(servers, h.prober, h.recorder, clock{now: t0}, slog.New(slog.NewTextHandler(h.logs, &slog.HandlerOptions{ReplaceAttr: dropTime})))
	return h
}

// onlyRound is the one round h recorded.
func (h *harness) onlyRound(t *testing.T) []store.BuilderProbe {
	t.Helper()
	if len(h.recorder.rounds) != 1 {
		t.Fatalf("recorded %d rounds, want 1", len(h.recorder.rounds))
	}
	return h.recorder.rounds[0]
}

func TestARoundRecordsEveryPlatform(t *testing.T) {
	h := newHarness()
	h.prober.results[arm64Addr] = result{err: status.Error(codes.Unavailable, "connection refused")}
	h.m.ProbeAll(context.Background())
	want := []store.BuilderProbe{
		{Platform: "linux/amd64", Address: amd64Addr, State: "healthy", Workers: 1, CheckedAt: t0},
		{Platform: "linux/arm64", Address: arm64Addr, State: "unreachable", CheckedAt: t0,
			Error: "rpc error: code = Unavailable desc = connection refused"},
	}
	if got := h.onlyRound(t); !slices.Equal(got, want) {
		t.Fatalf("recorded %+v, want %+v", got, want)
	}
}

func TestEachChangeIsLoggedAtItsLevel(t *testing.T) {
	h := newHarness()
	h.recorder.changes = []store.BuilderProbeChange{
		{Probe: store.BuilderProbe{Platform: "linux/amd64", Address: amd64Addr, State: "healthy", Workers: 1}},
		{Previous: "healthy", Probe: store.BuilderProbe{Platform: "linux/arm64", Address: arm64Addr,
			State: "refused", Error: "x509: certificate signed by unknown authority"}},
		{Previous: "unreachable", Probe: store.BuilderProbe{Platform: "linux/riscv64", Address: "tcp://bk-riscv:1234",
			State: "healthy", Workers: 2}},
	}
	h.m.ProbeAll(context.Background())
	want := []string{
		`level=INFO msg="builder linux/amd64: healthy" platform=linux/amd64 address=tcp://bk-amd64:1234 state=healthy workers=1`,
		`level=WARN msg="builder linux/arm64: healthy -> refused: x509: certificate signed by unknown authority" ` +
			`platform=linux/arm64 address=tcp://bk-arm64:1234 state=refused workers=0 err="x509: certificate signed by unknown authority"`,
		`level=INFO msg="builder linux/riscv64: unreachable -> healthy" platform=linux/riscv64 address=tcp://bk-riscv:1234 state=healthy workers=2`,
	}
	if got := logLines(h.logs); !slices.Equal(got, want) {
		t.Fatalf("logs\n%q\nwant\n%q", got, want)
	}
}

func TestNoChangeLogsNothing(t *testing.T) {
	h := newHarness()
	h.m.ProbeAll(context.Background())
	if h.logs.Len() != 0 {
		t.Fatalf("logs %q without a change, want none", h.logs.String())
	}
}

func TestAFailedRecordIsLogged(t *testing.T) {
	h := newHarness()
	h.recorder.err = errors.New("connection reset")
	h.recorder.changes = []store.BuilderProbeChange{{Probe: store.BuilderProbe{Platform: "linux/amd64", State: "healthy"}}}
	h.m.ProbeAll(context.Background())
	want := []string{`level=WARN msg="recording the builder probes failed" err="connection reset"`}
	if got := logLines(h.logs); !slices.Equal(got, want) {
		t.Fatalf("logs %q, want %q", got, want)
	}
}

func TestAProbePastTheTimeoutIsUnreachable(t *testing.T) {
	h := newHarness()
	h.prober.block[amd64Addr] = true
	// The fake waits for the probe's own deadline, so keep it short.
	h.m.timeout = time.Millisecond
	h.m.ProbeAll(context.Background())
	got := h.onlyRound(t)
	if got[0].State != "unreachable" || got[0].Error != context.DeadlineExceeded.Error() {
		t.Fatalf("amd64 = %+v, want unreachable on the deadline", got[0])
	}
	if got[1].State != "healthy" {
		t.Fatalf("arm64 = %+v, want healthy", got[1])
	}
}

func TestEveryProbeRunsUnderTheProbeTimeout(t *testing.T) {
	h := newHarness()
	h.m.ProbeAll(context.Background())
	for _, addr := range []string{amd64Addr, arm64Addr} {
		if d, ok := h.prober.deadlines[addr]; !ok || d <= 0 || d > ProbeTimeout {
			t.Errorf("%s probed with %v left (deadline set: %v), want within %v", addr, d, ok, ProbeTimeout)
		}
	}
}

func TestARoundCutShortRecordsNothing(t *testing.T) {
	h := newHarness()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h.m.ProbeAll(ctx)
	if len(h.recorder.rounds) != 0 || h.logs.Len() != 0 {
		t.Fatalf("recorded %+v, logged %q after a cancelled round; want neither", h.recorder.rounds, h.logs.String())
	}
}

// logLines are the lines logged to buf.
func logLines(buf *bytes.Buffer) []string {
	return strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
}

// dropTime drops the record's time from the logs: the assertions are
// exact.
func dropTime(groups []string, a slog.Attr) slog.Attr {
	if len(groups) == 0 && a.Key == slog.TimeKey {
		return slog.Attr{}
	}
	return a
}
