package fonderie

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	snapA = `{"generatedAt":"2026-11-28T12:00:00Z","queues":[]}`
	snapB = `{"generatedAt":"2026-11-28T12:01:00Z","builders":[],"queues":[]}`
	// testIdle is a set idle timeout, handed to the fake timer.
	testIdle = 20 * time.Second
	// keepaliveCount is how many keepalives the chatty fonderie sends.
	keepaliveCount = 3
)

var (
	timeA = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	timeB = time.Date(2026, 11, 28, 12, 1, 0, 0, time.UTC)
)

// fakeTimer is an idle timer the test fires itself.
type fakeTimer struct {
	d      time.Duration
	fire   func()
	resets atomic.Int32
	// reset receives the first reset.
	reset chan struct{}
}

func (f *fakeTimer) Reset(time.Duration) bool {
	if f.resets.Add(1) == 1 {
		close(f.reset)
	}
	return true
}

func (f *fakeTimer) Stop() bool { return true }

// fakeTimers is an AfterFunc handing each idle timer to the test.
func fakeTimers(timers chan<- *fakeTimer) func(time.Duration, func()) Timer {
	return func(d time.Duration, f func()) Timer {
		ft := &fakeTimer{d: d, fire: f, reset: make(chan struct{})}
		timers <- ft
		return ft
	}
}

// scriptedEvents answers each connection to the event stream with the next
// of its replies, then repeats the last one.
type scriptedEvents struct {
	replies []func(w http.ResponseWriter, r *http.Request)
	calls   chan int // receives each connection's index
}

func (s *scriptedEvents) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != eventsPath || r.Header.Get("Authorization") != "Bearer "+testToken ||
		r.Header.Get("Accept") != contentEventStream {
		http.Error(w, "unexpected request", http.StatusTeapot)
		return
	}
	i := <-s.calls
	s.replies[min(i, len(s.replies)-1)](w, r)
}

// events sends these event frames, then closes the connection.
func events(frames ...string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentEventStream)
		for _, f := range frames {
			_, _ = fmt.Fprint(w, f)
		}
	}
}

func status(code int, body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = fmt.Fprint(w, body)
	}
}

func snapshotFrame(data string) string { return "event: snapshot\ndata: " + data + "\n\n" }

// streamHarness runs a Client's Stream against scripted connections, with a
// sleep that hands every backoff to the test and returns at once.
type streamHarness struct {
	snaps  <-chan Snapshot
	errs   chan error
	sleeps chan time.Duration
	cancel context.CancelFunc
}

func newStreamHarness(t *testing.T, edit func(*Client), replies ...func(http.ResponseWriter, *http.Request)) *streamHarness {
	t.Helper()
	calls := make(chan int, 1)
	script := &scriptedEvents{replies: replies, calls: calls}
	ts := httptest.NewServer(script)
	t.Cleanup(ts.Close)
	go func() {
		for i := 0; ; i++ {
			select {
			case calls <- i:
			case <-t.Context().Done():
				return
			}
		}
	}()
	ctx, cancel := context.WithCancel(t.Context())
	h := &streamHarness{errs: make(chan error), sleeps: make(chan time.Duration), cancel: cancel}
	c := &Client{BaseURL: ts.URL, Token: staticToken, StreamHTTP: ts.Client(),
		Sleep: func(ctx context.Context, d time.Duration) error {
			select {
			case h.sleeps <- d:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}}
	if edit != nil {
		edit(c)
	}
	snaps, err := c.Stream(ctx, func(err error) {
		select {
		case h.errs <- err:
		case <-ctx.Done():
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	h.snaps = snaps
	t.Cleanup(cancel)
	return h
}

func (h *streamHarness) snapshot(t *testing.T) Snapshot {
	t.Helper()
	snap, ok := <-h.snaps
	if !ok {
		t.Fatal("stream closed")
	}
	return snap
}

// failure reads the next connection's error and the backoff after it.
func (h *streamHarness) failure(t *testing.T) (time.Duration, error) {
	t.Helper()
	err := <-h.errs
	return <-h.sleeps, err
}

func TestStreamReconnects(t *testing.T) {
	t.Parallel()
	h := newStreamHarness(t, nil,
		events(snapshotFrame(snapA)),
		events(": keepalive\n\n", snapshotFrame(snapB)),
		status(http.StatusServiceUnavailable, `{"error":"shutting down"}`),
		status(http.StatusServiceUnavailable, `{"error":"shutting down"}`),
	)
	if got := h.snapshot(t); !got.GeneratedAt.Equal(timeA) {
		t.Errorf("first at %s, want %s", got.GeneratedAt, timeA)
	}
	if d, err := h.failure(t); !errors.Is(err, errStreamEnded) || d != MinBackoff {
		t.Errorf("after the first close: %v, backoff %s; want errStreamEnded, %s", err, d, MinBackoff)
	}
	if got := h.snapshot(t); !got.GeneratedAt.Equal(timeB) || got.Builders == nil {
		t.Errorf("second at %s (builders %v), want %s with an empty builder list", got.GeneratedAt, got.Builders, timeB)
	}
	if d, err := h.failure(t); !errors.Is(err, errStreamEnded) || d != MinBackoff {
		t.Errorf("after the second close: %v, backoff %s; want errStreamEnded, %s (reset)", err, d, MinBackoff)
	}
	var fe *Error
	if d, err := h.failure(t); !errors.As(err, &fe) || fe.Status != http.StatusServiceUnavailable ||
		fe.Message != "shutting down" || d != 2*MinBackoff {
		t.Errorf("refused: %v, backoff %s; want a 503 shutting down, %s", err, d, 2*MinBackoff)
	}
	if d, _ := h.failure(t); d != 4*MinBackoff {
		t.Errorf("refused again: backoff %s, want %s", d, 4*MinBackoff)
	}
}

func TestStreamBackoffDoublesToItsCap(t *testing.T) {
	t.Parallel()
	h := newStreamHarness(t, nil, status(http.StatusInternalServerError, `{"error":"internal error"}`))
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second,
		16 * time.Second, MaxBackoff, MaxBackoff}
	var got []time.Duration
	for range want {
		d, _ := h.failure(t)
		got = append(got, d)
	}
	if !slices.Equal(got, want) {
		t.Errorf("backoffs = %v, want %v", got, want)
	}
}

func TestStreamEndsWithItsContext(t *testing.T) {
	t.Parallel()
	h := newStreamHarness(t, nil, events(snapshotFrame(snapA)))
	h.snapshot(t)
	h.cancel()
	for range h.snaps {
		t.Error("a snapshot after the context ended")
	}
}

func TestStreamBadEvent(t *testing.T) {
	t.Parallel()
	h := newStreamHarness(t, nil, events(snapshotFrame(`{"queues":`)))
	if _, err := h.failure(t); err == nil || !strings.HasPrefix(err.Error(), "fonderie event: ") {
		t.Errorf("err = %v, want a fonderie event error", err)
	}
}

func TestStreamSilentConnection(t *testing.T) {
	t.Parallel()
	silent := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentEventStream)
		w.WriteHeader(http.StatusOK)
		http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}
	timers := make(chan *fakeTimer, 1)
	h := newStreamHarness(t, func(c *Client) { c.IdleTimeout = testIdle; c.AfterFunc = fakeTimers(timers) }, silent)
	ft := <-timers
	if ft.d != testIdle {
		t.Errorf("idle timer of %s, want %s", ft.d, testIdle)
	}
	// The answer's headers reset the timer: wait for them, so the timer
	// fires on a connection already answered.
	<-ft.reset
	ft.fire()
	if _, err := h.failure(t); !errors.Is(err, errStreamIdle) {
		t.Errorf("err = %v, want errStreamIdle", err)
	}
}

func TestStreamNoAnswer(t *testing.T) {
	t.Parallel()
	mute := func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
	timers := make(chan *fakeTimer, 1)
	h := newStreamHarness(t, func(c *Client) { c.AfterFunc = fakeTimers(timers) }, mute)
	ft := <-timers
	if ft.d != DefaultIdleTimeout {
		t.Errorf("idle timer of %s, want the default %s", ft.d, DefaultIdleTimeout)
	}
	ft.fire()
	if _, err := h.failure(t); !errors.Is(err, errStreamIdle) {
		t.Errorf("err = %v, want errStreamIdle", err)
	}
}

func TestStreamKeepalivesResetTheIdleTimer(t *testing.T) {
	t.Parallel()
	chatty := events(strings.Repeat(": keepalive\n\n", keepaliveCount), snapshotFrame(snapA))
	timers := make(chan *fakeTimer, 1)
	h := newStreamHarness(t, func(c *Client) { c.AfterFunc = fakeTimers(timers) }, chatty)
	ft := <-timers
	h.snapshot(t)
	if _, err := h.failure(t); !errors.Is(err, errStreamEnded) {
		t.Errorf("err = %v, want errStreamEnded", err)
	}
	// One reset for the headers, one per line: 2 per keepalive, 3 for
	// the snapshot's.
	if got, want := int(ft.resets.Load()), 1+2*keepaliveCount+3; got != want {
		t.Errorf("idle timer reset %d times, want %d", got, want)
	}
}

func TestIdleTimeoutDefault(t *testing.T) {
	t.Parallel()
	if got, want := (&Client{}).idleTimeout(), 45*time.Second; got != want || DefaultIdleTimeout != want {
		t.Errorf("default idle timeout = %s, want %s", got, want)
	}
	if got := (&Client{IdleTimeout: testIdle}).idleTimeout(); got != testIdle {
		t.Errorf("set idle timeout = %s, want %s", got, testIdle)
	}
}

func TestStreamRefusesBadURL(t *testing.T) {
	t.Parallel()
	for _, base := range []string{"fonderie.svc:8080", "ftp://fonderie", "http://", "http://[::1"} {
		c := &Client{BaseURL: base, Token: staticToken}
		if _, err := c.Stream(t.Context(), nil); err == nil || !strings.HasPrefix(err.Error(), "fonderie URL") {
			t.Errorf("%q: err = %v, want a fonderie URL error", base, err)
		}
	}
}

func TestReadEvents(t *testing.T) {
	t.Parallel()
	input := ": comment\n" +
		"event: other\ndata: {}\n\n" + // not a snapshot
		"data: " + snapA + "\n\n" + // no event name
		"event: snapshot\n\n" + // no data
		"id: 7\nevent: snapshot\r\ndata: {\"generatedAt\":\"2026-11-28T12:00:00Z\",\ndata:\"queues\":[]}\n\n" +
		snapshotFrame(snapB)
	out := make(chan Snapshot, 2)
	lines := 0
	delivered, err := readEvents(t.Context(), strings.NewReader(input), maxBody, func() { lines++ }, out)
	close(out)
	if !delivered || !errors.Is(err, errStreamEnded) {
		t.Errorf("readEvents = %v, %v; want delivered and errStreamEnded", delivered, err)
	}
	var got []time.Time
	for s := range out {
		got = append(got, s.GeneratedAt)
	}
	if want := []time.Time{timeA, timeB}; !slices.EqualFunc(got, want, time.Time.Equal) {
		t.Errorf("snapshots at %v, want %v", got, want)
	}
	if wantLines := strings.Count(input, "\n"); lines != wantLines {
		t.Errorf("heard %d lines, want %d", lines, wantLines)
	}
}

func TestReadEventsCapsAnEventsData(t *testing.T) {
	t.Parallel()
	const limit = 16
	atLimit := "data: aaaaaaa\ndata: bbbbbbbb\n\n" // 7 + newline + 8 bytes
	input := atLimit + atLimit +                   // the count restarts at each event
		"data: aaaaaaa\ndata: bbbbbbbbb\n" // 17 bytes, no line over the limit
	out := make(chan Snapshot)
	lines := 0
	delivered, err := readEvents(t.Context(), strings.NewReader(input), limit, func() { lines++ }, out)
	if delivered || !errors.Is(err, errEventLarge) {
		t.Errorf("readEvents = %v, %v; want nothing delivered and errEventLarge", delivered, err)
	}
	if wantLines := strings.Count(input, "\n"); lines != wantLines {
		t.Errorf("stopped after %d lines, want %d: at the last one", lines, wantLines)
	}
}

func TestReadEventsCapsOneLine(t *testing.T) {
	t.Parallel()
	const limit = 16
	input := "data: aaaaaaaaaaa\n" // 17 bytes before its newline
	out := make(chan Snapshot)
	lines := 0
	delivered, err := readEvents(t.Context(), strings.NewReader(input), limit, func() { lines++ }, out)
	if delivered || !errors.Is(err, bufio.ErrTooLong) {
		t.Fatalf("readEvents = %v, %v; want nothing delivered and bufio.ErrTooLong", delivered, err)
	}
	if want := "fonderie: reading the event stream: " + bufio.ErrTooLong.Error(); err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
	if lines != 0 {
		t.Errorf("heard %d lines, want 0", lines)
	}
}
