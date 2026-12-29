package webapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// fakeTicker hands the stream the test's ticks, and tells the test each
// time the stream comes back for one (its previous poll is done).
type fakeTicker struct {
	ticks   chan time.Time
	ready   chan struct{}
	stopped bool
}

func (f *fakeTicker) C() <-chan time.Time {
	f.ready <- struct{}{}
	return f.ticks
}

func (f *fakeTicker) Stop() { f.stopped = true }

// driven is a stream under test: its handler runs until done closes.
type driven struct {
	t      *testing.T
	ticker *fakeTicker
	rec    *httptest.ResponseRecorder
	cancel context.CancelFunc
	done   chan struct{}
	ticked bool
}

// open starts a GET of target as the owner with header Last-Event-ID
// lastID (none when "").
func open(t *testing.T, a *API, target, lastID string) *driven {
	t.Helper()
	h := http.Header{}
	h.Set(OwnerHeader, owner)
	if lastID != "" {
		h.Set("Last-Event-ID", lastID)
	}
	return openOn(t, a, a.Handler(), target, h)
}

// openOn starts a GET of target with headers hdr on handler h of a.
func openOn(t *testing.T, a *API, h http.Handler, target string, hdr http.Header) *driven {
	t.Helper()
	ft := &fakeTicker{ticks: make(chan time.Time), ready: make(chan struct{})}
	a.newTicker = func(d time.Duration) ticker {
		if d != PollInterval {
			t.Errorf("ticker interval %s, want %s", d, PollInterval)
		}
		return ft
	}
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, target, nil).WithContext(ctx)
	req.Header = hdr
	d := &driven{t: t, ticker: ft, rec: httptest.NewRecorder(), cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(d.done)
		h.ServeHTTP(d.rec, req)
	}()
	t.Cleanup(func() { d.close() })
	return d
}

// idle waits until the stream waits for its next tick; false when it
// ended instead.
func (d *driven) idle() bool {
	select {
	case <-d.ticker.ready:
		return true
	case <-d.done:
		return false
	}
}

// tick sends one tick and waits for its poll to finish; false when the
// stream ended.
func (d *driven) tick() bool {
	d.ticked = true
	select {
	case d.ticker.ticks <- stamp:
	case <-d.done:
		return false
	}
	return d.idle()
}

// close ends the stream (the client going away) and returns its output.
func (d *driven) close() string {
	d.cancel()
	for {
		select {
		case <-d.ticker.ready:
		case <-d.done:
			return d.rec.Body.String()
		}
	}
}

// ended waits for a stream that ends by itself and returns its output.
func (d *driven) ended() string {
	<-d.done
	return d.rec.Body.String()
}

const taskData = `{"id":"1","project":"gordon","title":"T","status":"%s","mode":"DO",` +
	`"local":false,"manualSteps":false,"fixSuggestions":false,"kind":"TASK","autoMerge":false,"archived":false,"deleted":false,"createdAt":"2026-12-06T12:00:00Z",` +
	`"updatedAt":"2026-12-06T12:00:00Z","snoozedUntilUnblocked":false,"openBlockers":0,"priority":"NORMAL","tags":[],"awaitingApproval":false,"planAwaitingApproval":false}`

func taskEvent(status string) string {
	return "event: task\ndata: " + fmt.Sprintf(taskData, status) + "\n\n"
}

func entry(id int64) store.TranscriptRecord {
	return store.TranscriptRecord{ID: id, At: stamp, Source: "gordon", Kind: "run_event", Detail: "started"}
}

func entryEvent(id int64) string {
	return fmt.Sprintf("id: %d\nevent: entry\ndata: {\"id\":\"%d\",\"at\":\"2026-12-06T12:00:00Z\","+
		"\"source\":\"gordon\",\"kind\":\"run_event\",\"author\":\"\",\"detail\":\"started\",\"ref\":\"\",\"body\":\"\"}\n\n",
		id, id)
}

const retry = "retry: 3000\n\n"

func streamStore(entries ...int64) *graphtest.Store {
	s := &graphtest.Store{Views: []store.TaskView{taskView(1, store.StatusRunning)},
		Entries: map[int64][]store.TranscriptRecord{}}
	for _, id := range entries {
		s.Entries[1] = append(s.Entries[1], entry(id))
	}
	return s
}

func TestStreamSendsTheTaskThenItsEntries(t *testing.T) {
	s := streamStore(3, 5)
	d := open(t, newAPI(s, nil), "/api/tasks/1/events", "")
	if !d.idle() {
		t.Fatal("stream ended before its first tick")
	}
	h := d.rec.Header()
	if h.Get("Content-Type") != "text/event-stream" || h.Get("Cache-Control") != "no-store" ||
		h.Get("X-Accel-Buffering") != "no" || d.rec.Code != http.StatusOK {
		t.Errorf("answer %d %v, want 200 text/event-stream, no-store, unbuffered", d.rec.Code, h)
	}
	if got, want := d.close(), retry+taskEvent("RUNNING")+entryEvent(3)+entryEvent(5); got != want {
		t.Fatalf("stream\n%q\nwant\n%q", got, want)
	}
	if !d.ticker.stopped {
		t.Error("ticker not stopped")
	}
}

func TestStreamSendsChangesAsTheyHappen(t *testing.T) {
	s := streamStore(3)
	d := open(t, newAPI(s, nil), "/api/tasks/1/events", "")
	d.idle()
	d.tick() // nothing new: nothing sent
	s.Lock()
	s.Entries[1] = append(s.Entries[1], entry(4), entry(9))
	s.Unlock()
	d.tick()
	s.Lock()
	s.Views[0].Row.Status = store.StatusReview
	s.Unlock()
	d.tick()
	want := retry + taskEvent("RUNNING") + entryEvent(3) + entryEvent(4) + entryEvent(9) + taskEvent("REVIEW")
	if got := d.close(); got != want {
		t.Fatalf("stream\n%q\nwant\n%q", got, want)
	}
}

func TestStreamStartsAfterTheGivenEntry(t *testing.T) {
	for name, c := range map[string]struct{ target, lastID string }{
		"after":         {"/api/tasks/1/events?after=5", ""},
		"Last-Event-ID": {"/api/tasks/1/events", "5"},
		"both":          {"/api/tasks/1/events?after=3", "5"},
	} {
		d := open(t, newAPI(streamStore(3, 5, 8), nil), c.target, c.lastID)
		d.idle()
		if got, want := d.close(), retry+taskEvent("RUNNING")+entryEvent(8); got != want {
			t.Errorf("%s: stream %q, want %q", name, got, want)
		}
	}
}

func TestStreamPagesThroughEveryEntry(t *testing.T) {
	ids := make([]int64, 2*streamPage+1)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	s := streamStore(ids...)
	d := open(t, newAPI(s, nil), "/api/tasks/1/events", "")
	d.idle()
	out := d.close()
	if n := strings.Count(out, "event: entry\n"); n != len(ids) || !strings.HasSuffix(out, entryEvent(int64(len(ids)))) {
		t.Fatalf("%d entries sent, ending %q; want %d ending with the last", n, out[len(out)-200:], len(ids))
	}
	if s.Reads["TaskTranscript"] != 3 {
		t.Errorf("%d transcript reads, want 3 (two full pages and a short one)", s.Reads["TaskTranscript"])
	}
}

func TestStreamKeepsAnIdleConnectionAlive(t *testing.T) {
	s := streamStore()
	d := open(t, newAPI(s, nil), "/api/tasks/1/events", "")
	d.idle()
	for range keepaliveTicks - 1 {
		d.tick()
	}
	if strings.Contains(d.rec.Body.String(), "keepalive") {
		t.Fatalf("keepalive after %d idle ticks, want it after %d", keepaliveTicks-1, keepaliveTicks)
	}
	d.tick()
	s.Lock()
	s.Entries[1] = append(s.Entries[1], entry(7))
	s.Unlock()
	d.tick() // an event resets the idle count
	for range keepaliveTicks - 1 {
		d.tick()
	}
	want := retry + taskEvent("RUNNING") + ": keepalive\n\n" + entryEvent(7)
	if got := d.close(); got != want {
		t.Fatalf("stream\n%q\nwant\n%q", got, want)
	}
}

func TestStreamKeepaliveRepeatsEveryInterval(t *testing.T) {
	d := open(t, newAPI(streamStore(), nil), "/api/tasks/1/events", "")
	d.idle()
	for range 2*keepaliveTicks + keepaliveTicks - 1 {
		d.tick()
	}
	want := retry + taskEvent("RUNNING") + ": keepalive\n\n" + ": keepalive\n\n"
	if got := d.close(); got != want {
		t.Fatalf("stream after %d idle ticks\n%q\nwant\n%q (one keepalive per %d ticks)", 3*keepaliveTicks-1, got,
			want, keepaliveTicks)
	}
}

func TestStreamEndsOnShutdownWithAPlannedReconnect(t *testing.T) {
	a := newAPI(streamStore(), nil)
	d := open(t, a, "/api/tasks/1/events", "")
	d.idle()
	a.Shutdown()
	a.Shutdown() // a second call is harmless
	if got, want := d.ended(), retry+taskEvent("RUNNING")+"event: reconnect\ndata: {}\n\n"; got != want {
		t.Fatalf("stream %q, want %q", got, want)
	}
	if !d.ticker.stopped {
		t.Error("ticker not stopped")
	}
}

func TestStreamEndsAfterItsLifetime(t *testing.T) {
	d := open(t, newAPI(streamStore(), nil), "/api/tasks/1/events", "")
	d.idle()
	for i := range lifetimeTicks {
		if !d.tick() && i != lifetimeTicks-1 {
			t.Fatalf("stream ended after %d ticks, want %d", i+1, lifetimeTicks)
		}
	}
	out := d.ended()
	if !strings.HasPrefix(out, retry+taskEvent("RUNNING")) ||
		!strings.HasSuffix(out, "event: reconnect\ndata: {}\n\n") || strings.Contains(out, "event: gone") {
		t.Fatalf("stream %q, want the task, keepalives, and planned reconnect", out)
	}
}

func TestStreamSaysGoneWhenTheTaskDisappears(t *testing.T) {
	s := streamStore()
	d := open(t, newAPI(s, nil), "/api/tasks/1/events", "")
	d.idle()
	s.Lock()
	s.Views = nil
	s.Unlock()
	if d.tick() {
		t.Fatal("stream still open after its task disappeared")
	}
	want := retry + taskEvent("RUNNING") + "event: gone\ndata: {\"error\":\"no such task\"}\n\n"
	if got := d.ended(); got != want {
		t.Fatalf("stream %q, want %q", got, want)
	}
}

func TestStreamClosesOnAFailedReadAndLogsIt(t *testing.T) {
	var logs bytes.Buffer
	s := streamStore()
	d := open(t, newAPI(s, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{ReplaceAttr: noTime}))),
		"/api/tasks/1/events", "")
	d.idle()
	s.Lock()
	s.Err = errors.New("connection reset")
	s.Unlock()
	if d.tick() {
		t.Fatal("stream still open after a failed read")
	}
	if got, want := d.ended(), retry+taskEvent("RUNNING"); got != want {
		t.Fatalf("stream %q, want %q", got, want)
	}
	if want := "level=WARN msg=\"event stream read failed\" error=\"connection reset\"\n"; logs.String() != want {
		t.Fatalf("log %q, want %q", logs.String(), want)
	}
}

func TestStreamRefusals(t *testing.T) {
	a := newAPI(streamStore(), nil)
	h := a.Handler()
	wantRefusal(t, serve(h, http.MethodGet, "/api/tasks/x/events", owner, ""), http.StatusBadRequest, ErrBadTaskID)
	wantRefusal(t, serve(h, http.MethodGet, "/api/tasks/0/events", owner, ""), http.StatusBadRequest, ErrBadTaskID)
	wantRefusal(t, serve(h, http.MethodGet, "/api/tasks/1/events?after=-1", owner, ""), http.StatusBadRequest, ErrBadAfter)
	wantRefusal(t, serve(h, http.MethodGet, "/api/tasks/-1/events", owner, ""), http.StatusBadRequest, ErrBadTaskID)
	wantRefusal(t, serve(h, http.MethodGet, "/api/tasks/1/events?after=0", owner, ""), http.StatusBadRequest, ErrBadAfter)
	req := httptest.NewRequest(http.MethodGet, "/api/tasks/1/events", nil)
	req.Header.Set(OwnerHeader, owner)
	req.Header.Set("Last-Event-ID", "abc")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	wantRefusal(t, rec, http.StatusBadRequest, ErrBadAfter)
	wantRefusal(t, serve(h, http.MethodGet, "/api/tasks/2/events", owner, ""), http.StatusNotFound, ErrNoTask)
	rec = serve(h, http.MethodPost, "/api/tasks/1/events", owner, "")
	wantRefusal(t, rec, http.StatusMethodNotAllowed, ErrMethodNotAllowed)
	if rec.Header().Get("Allow") != http.MethodGet {
		t.Errorf("Allow %q, want GET", rec.Header().Get("Allow"))
	}
}

func TestStreamRefusesWhenTheStoreFails(t *testing.T) {
	var logs bytes.Buffer
	s := streamStore()
	s.Err = errors.New("connection refused")
	h := newAPI(s, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{ReplaceAttr: noTime}))).Handler()
	wantRefusal(t, serve(h, http.MethodGet, "/api/tasks/1/events", owner, ""), http.StatusServiceUnavailable, ErrUnavailable)
	if want := "level=WARN msg=\"event stream read failed\" error=\"connection refused\"\n"; logs.String() != want {
		t.Fatalf("log %q, want %q", logs.String(), want)
	}
}

func TestStreamRefusesWhenBusy(t *testing.T) {
	a := newAPI(streamStore(), nil)
	for range maxStreams {
		a.streamSlots <- struct{}{}
	}
	wantRefusal(t, serve(a.Handler(), http.MethodGet, "/api/tasks/1/events", owner, ""),
		http.StatusServiceUnavailable, ErrBusy)
}

func TestStreamIntervalsAreWholeTicks(t *testing.T) {
	if keepaliveTicks < 1 || time.Duration(keepaliveTicks)*PollInterval != KeepaliveInterval ||
		time.Duration(lifetimeTicks)*PollInterval != StreamLifetime {
		t.Fatalf("keepalive %d ticks, lifetime %d ticks of %s: want %s and %s exactly", keepaliveTicks, lifetimeTicks,
			PollInterval, KeepaliveInterval, StreamLifetime)
	}
}

func TestTokenRecheckIntervalsAreWholeTicks(t *testing.T) {
	if tokenTicks < 1 || time.Duration(tokenTicks)*PollInterval != TokenRecheckInterval {
		t.Fatalf("token check every %d ticks of %s: want %s exactly", tokenTicks, PollInterval, TokenRecheckInterval)
	}
	if guardTicks < 1 || time.Duration(guardTicks)*TokenRecheckInterval != StreamLifetime {
		t.Fatalf("GraphQL stream lifetime %d checks of %s: want %s exactly", guardTicks, TokenRecheckInterval, StreamLifetime)
	}
}
