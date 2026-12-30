package webapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

const (
	subscription = `subscription { builds { snapshot { queues { image } } } }`
	emptyEvent   = "event: next\ndata: {\"data\":{\"builds\":{\"snapshot\":{\"queues\":[]}}}}\n\n"
	appEvent     = "event: next\ndata: {\"data\":{\"builds\":{\"snapshot\":{\"queues\":[{\"image\":\"app\"}]}}}}\n\n"
	complete     = "event: complete\n\n"
	// opened is what gqlgen's transport writes first.
	opened = ":\n\n"
)

// buildsAPI is the API over s, its builds subscription ticking on ticks
// (nil: never), logging to log (nil: nowhere).
func buildsAPI(s *graphtest.Store, ticks chan time.Time, log *bytes.Buffer) *API {
	l := slog.New(slog.DiscardHandler)
	if log != nil {
		l = slog.New(slog.NewTextHandler(log, nil))
	}
	return New(Config{Store: s, Owner: owner, Routing: testRouting(), Log: l,
		BuildsTicker: func() (<-chan time.Time, func()) { return ticks, func() {} }})
}

// tellingRecorder is a recorder that tells writes of each write.
type tellingRecorder struct {
	*httptest.ResponseRecorder
	writes chan string
}

func (r tellingRecorder) Write(b []byte) (int, error) {
	n, err := r.ResponseRecorder.Write(b)
	r.writes <- string(b)
	return n, err
}

// subscribed is a subscription under test, each of its writes told.
type subscribed struct {
	*driven
	writes chan string
}

// written waits for the stream's next write.
func (s subscribed) written() string {
	select {
	case w := <-s.writes:
		return w
	case <-s.done:
		s.t.Fatal("stream ended")
		return ""
	}
}

// subscribeOn starts the builds subscription on handler h of a with
// headers hdr, its ticker driven by the test.
func subscribeOn(t *testing.T, a *API, h http.Handler, hdr http.Header) subscribed {
	t.Helper()
	ft := &fakeTicker{ticks: make(chan time.Time), ready: make(chan struct{})}
	a.newTicker = func(d time.Duration) ticker {
		if d != TokenRecheckInterval {
			t.Errorf("ticker interval %s, want %s", d, TokenRecheckInterval)
		}
		return ft
	}
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, PathGraphQL, strings.NewReader(query(subscription))).WithContext(ctx)
	req.Header = hdr
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", contentEventStream)
	d := &driven{t: t, ticker: ft, rec: httptest.NewRecorder(), cancel: cancel, done: make(chan struct{})}
	w := tellingRecorder{ResponseRecorder: d.rec, writes: make(chan string, maxTestWrites)}
	go func() {
		defer close(d.done)
		h.ServeHTTP(w, req)
	}()
	t.Cleanup(func() { d.close() })
	return subscribed{driven: d, writes: w.writes}
}

// opens waits for the stream's opening and its first answer, the empty
// builds.
func (s subscribed) opens() {
	s.t.Helper()
	for _, want := range []string{opened, emptyEvent} {
		if w := s.written(); w != want {
			s.t.Fatalf("write %q, want %q", w, want)
		}
	}
}

// maxTestWrites bounds the writes a test stream makes without the test
// reading them.
const maxTestWrites = 16

func ownerHeader() http.Header {
	h := http.Header{}
	h.Set(OwnerHeader, owner)
	return h
}

func TestBuildsSubscriptionSendsEachChange(t *testing.T) {
	s, ticks := &graphtest.Store{}, make(chan time.Time)
	a := buildsAPI(s, ticks, nil)
	// Every query slot taken: a stream holds a stream slot, not one of
	// them.
	for range maxQueries {
		a.querySlots <- struct{}{}
	}
	d := subscribeOn(t, a, a.Handler(), ownerHeader())
	if !d.idle() {
		t.Fatalf("stream ended at once: %d %q", d.rec.Code, d.rec.Body.String())
	}
	if w := d.written(); w != opened {
		t.Fatalf("first write %q, want %q", w, opened)
	}
	if w := d.written(); w != emptyEvent {
		t.Fatalf("write %q, want %q", w, emptyEvent)
	}
	// A build is queued meanwhile: the next read tells the page.
	s.Lock()
	s.Builds = []store.ImageBuild{{ID: "b-1", Image: "app", Environment: "lab", State: store.BuildQueued}}
	s.Unlock()
	ticks <- stamp
	if w := d.written(); w != appEvent {
		t.Fatalf("write %q, want %q", w, appEvent)
	}
	if got, want := d.close(), opened+emptyEvent+appEvent+complete; got != want {
		t.Fatalf("stream %q, want %q", got, want)
	}
	hdr := d.rec.Header()
	if hdr.Get("Content-Type") != contentEventStream || hdr.Get("X-Accel-Buffering") != "no" ||
		hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers %v", hdr)
	}
	if len(a.streamSlots) != 0 {
		t.Errorf("%d stream slots still held", len(a.streamSlots))
	}
}

func TestBuildsSubscriptionIsBusyWithoutAStreamSlot(t *testing.T) {
	a := buildsAPI(&graphtest.Store{}, nil, nil)
	for range maxStreams {
		a.streamSlots <- struct{}{}
	}
	rec := call(a.Handler(), http.MethodPost, PathGraphQL, query(subscription), OwnerHeader+": "+owner,
		"Accept: "+contentEventStream)
	wantRefusal(t, rec, http.StatusServiceUnavailable, ErrBusy)
}

func TestBuildsSubscriptionEndsOnShutdown(t *testing.T) {
	a := buildsAPI(&graphtest.Store{}, nil, nil)
	d := subscribeOn(t, a, a.Handler(), ownerHeader())
	d.idle()
	d.opens()
	a.Shutdown()
	if got, want := d.ended(), opened+emptyEvent+complete; got != want {
		t.Fatalf("stream %q, want %q", got, want)
	}
}

func TestBuildsSubscriptionEndsAfterItsLifetime(t *testing.T) {
	a := buildsAPI(&graphtest.Store{}, nil, nil)
	d := subscribeOn(t, a, a.Handler(), ownerHeader())
	d.idle()
	d.opens()
	for i := 1; i < guardTicks; i++ {
		if !d.tick() {
			t.Fatalf("stream ended after %d ticks, want %d", i, guardTicks)
		}
	}
	d.ticker.ticks <- stamp
	if got, want := d.ended(), opened+emptyEvent+complete; got != want {
		t.Fatalf("stream %q, want %q", got, want)
	}
}

func TestBuildsSubscriptionEndsOnTokenRevocation(t *testing.T) {
	s := &graphtest.Store{}
	var log bytes.Buffer
	a, secret, _ := tokenAPI(t, s, &log)
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+secret)
	d := subscribeOn(t, a, a.TokenHandler(), hdr)
	d.idle()
	d.opens()
	if !d.tick() {
		t.Fatal("stream ended while its token holds")
	}
	if _, err := s.RevokeAPIToken(t.Context(), owner, 1); err != nil {
		t.Fatal(err)
	}
	d.ticker.ticks <- stamp
	if got, want := d.ended(), opened+emptyEvent+complete; got != want {
		t.Fatalf("stream %q, want %q", got, want)
	}
	if !strings.Contains(log.String(), "GraphQL stream ended: its API token no longer holds") ||
		strings.Contains(log.String(), secret) {
		t.Fatalf("log %q", log.String())
	}
}

// TestCancelBuildThroughTheAPI: the browser's cancelBuild is stored as
// the owner's command.
func TestCancelBuildThroughTheAPI(t *testing.T) {
	s := &graphtest.Store{}
	a := buildsAPI(s, nil, nil)
	rec := serve(a.Handler(), http.MethodPost, PathGraphQL, owner,
		query(`mutation { cancelBuild(id: "b-1", key: "k") { build duplicate } }`))
	if got, want := strings.TrimSpace(rec.Body.String()), `{"data":{"cancelBuild":{"build":"b-1","duplicate":false}}}`; got != want {
		t.Fatalf("answer %q, want %q", got, want)
	}
	if len(s.Commands) != 1 || s.Commands[0].Name != event.CommandCancelBuild || s.Commands[0].Build != "b-1" {
		t.Fatalf("commands %+v, want the cancel-build of b-1", s.Commands)
	}
}

// TestBuildRefusalsAreTheCallersMistake: a bad build id or build Task
// name is shown as it is, nothing logged.
func TestBuildRefusalsAreTheCallersMistake(t *testing.T) {
	for q, want := range map[string]error{
		`mutation { cancelBuild(id: "", key: "k") { build } }`: graph.ErrBadBuildID,
		`{ build(id: "B 1") { id } }`:                          graph.ErrBadBuildID,
		`{ buildOutput(taskName: "") { taskUid } }`:            graph.ErrBadTaskName,
	} {
		var log bytes.Buffer
		a := buildsAPI(&graphtest.Store{}, nil, &log)
		rec := serve(a.Handler(), http.MethodPost, PathGraphQL, owner, query(q))
		if got := rec.Body.String(); !strings.Contains(got, `"message":"`+want.Error()+`"`) || log.Len() != 0 {
			t.Errorf("%s: answer %q, log %q; want the refusal shown, nothing logged", q, got, log.String())
		}
	}
}

func TestStillHoldsLogsEachFailure(t *testing.T) {
	errStore := errors.New("store down")
	ended, end := context.WithCancel(t.Context())
	end()
	tests := []struct {
		name    string
		parent  context.Context
		timeout time.Duration
		check   tokenCheck
		wantErr error
		wantLog string
	}{
		{"holds", t.Context(), streamReadTimeout,
			func(context.Context) (string, error) { return "", nil }, nil, ""},
		{"revoked", t.Context(), streamReadTimeout,
			func(context.Context) (string, error) { return "revoked", nil }, errTokenEnded,
			`level=INFO msg="GraphQL stream ended: its API token no longer holds"`},
		{"store failure", t.Context(), streamReadTimeout,
			func(context.Context) (string, error) { return "", errStore }, errStore,
			`level=WARN msg="GraphQL stream token check failed" error="store down"`},
		{"check timed out", t.Context(), 0,
			func(ctx context.Context) (string, error) { return "", ctx.Err() }, context.DeadlineExceeded,
			`level=WARN msg="GraphQL stream token check failed" error="context deadline exceeded"`},
		{"stream ended", ended, streamReadTimeout,
			func(ctx context.Context) (string, error) { return "", ctx.Err() }, context.Canceled, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var log bytes.Buffer
			a := buildsAPI(&graphtest.Store{}, nil, &log)
			err := a.stillHolds(withTokenCheck(tt.parent, tt.check), tt.timeout)
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Errorf("stillHolds = %v, want %v", err, tt.wantErr)
			}
			got := log.String()
			if tt.wantLog == "" && got != "" || !strings.Contains(got, tt.wantLog) || strings.Count(got, "\n") > 1 {
				t.Errorf("log %q, want one line with %q", got, tt.wantLog)
			}
		})
	}
}

const (
	// raceKeepalive is a keep-alive interval short enough that a ping is
	// due whenever a stream ends.
	raceKeepalive = time.Microsecond
	// raceRounds are the streams a race test opens and ends.
	raceRounds = 200
	// typenameQuery is a query served over SSE: it ends at once.
	typenameQuery = `{ __typename }`
	// typenameStream is what typenameQuery's stream writes, pings aside.
	typenameStream = opened + "event: next\ndata: {\"data\":{\"__typename\":\"Query\"}}\n\n" + complete
	// ping is gqlgen's keep-alive comment.
	ping = ": ping\n\n"
)

// lateWriter is a recorder that counts in late the writes and flushes
// made once returned is set, when subscribe shut its stream's writer.
type lateWriter struct {
	*httptest.ResponseRecorder
	returned atomic.Bool
	late     *atomic.Int64
}

func (w *lateWriter) Write(b []byte) (int, error) {
	if w.returned.Load() {
		w.late.Add(1)
	}
	return w.ResponseRecorder.Write(b)
}

func (w *lateWriter) Flush() {
	if w.returned.Load() {
		w.late.Add(1)
	}
	w.ResponseRecorder.Flush()
}

func TestGraphQLStreamWritesNothingAfterItsHandlerReturns(t *testing.T) {
	a := buildsAPI(&graphtest.Store{}, nil, nil)
	_, a.graphqlStream, _ = newGraphQL(a.cfg, raceKeepalive)
	var current *lateWriter
	a.streamShut = func() { current.returned.Store(true) }
	h := a.Handler()
	var late atomic.Int64
	for round := range raceRounds {
		req := httptest.NewRequest(http.MethodPost, PathGraphQL, strings.NewReader(query(typenameQuery)))
		req.Header = ownerHeader()
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", contentEventStream)
		w := &lateWriter{ResponseRecorder: httptest.NewRecorder(), late: &late}
		current = w
		h.ServeHTTP(w, req)
		if !w.returned.Load() {
			t.Fatalf("round %d: subscribe returned without shutting its writer", round)
		}
		if body := strings.ReplaceAll(w.Body.String(), ping, ""); body != typenameStream {
			t.Fatalf("round %d: stream %q without its pings, want %q", round, body, typenameStream)
		}
	}
	if n := late.Load(); n != 0 {
		t.Fatalf("%d writes or flushes after the handler returned, want none", n)
	}
}

func TestNewStreamsKeepAliveEveryKeepaliveInterval(t *testing.T) {
	if got := buildsAPI(&graphtest.Store{}, nil, nil).streamKeepalive; got != KeepaliveInterval {
		t.Errorf("stream keep-alive every %v, want %v", got, KeepaliveInterval)
	}
}

func TestClosedStreamGuardStopsWritesAndFlushes(t *testing.T) {
	rec := httptest.NewRecorder()
	g := &streamGuard{}
	d := deadlineWriter{ResponseWriter: rec, rc: http.NewResponseController(rec), g: g}
	if n, err := d.Write([]byte("a")); n != 1 || err != nil {
		t.Fatalf("open Write = %d, %v, want 1, nil", n, err)
	}
	d.Flush()
	if !rec.Flushed {
		t.Fatal("open Flush did not reach the writer")
	}
	g.close()
	rec.Flushed = false
	if n, err := d.Write([]byte("b")); n != 0 || !errors.Is(err, errStreamClosed) {
		t.Fatalf("closed Write = %d, %v, want 0, %v", n, err, errStreamClosed)
	}
	d.Flush()
	if rec.Flushed {
		t.Error("closed Flush reached the writer")
	}
	if got := rec.Body.String(); got != "a" {
		t.Errorf("body %q, want %q", got, "a")
	}
}
