package webapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/fonderie"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
)

// feedFonderie is a graph.Fonderie whose Watch relays feed until its
// context ends, and whose Cancel answers err.
type feedFonderie struct {
	feed chan fonderie.State
	err  error
}

func (f *feedFonderie) State(context.Context) fonderie.State { return fonderie.State{} }

func (f *feedFonderie) Watch(ctx context.Context) <-chan fonderie.State {
	out := make(chan fonderie.State)
	go func() {
		defer close(out)
		for {
			select {
			case st := <-f.feed:
				select {
				case out <- st:
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

func (f *feedFonderie) Cancel(context.Context, string, string) (fonderie.CancelResult, error) {
	return fonderie.CancelResult{}, f.err
}

var downSince = time.Date(2026, 12, 9, 9, 30, 0, 0, time.UTC)

const (
	subscription = `subscription { builds { status downSince } }`
	upEvent      = "event: next\ndata: {\"data\":{\"builds\":{\"status\":\"UP\",\"downSince\":null}}}\n\n"
	downEvent    = "event: next\ndata: {\"data\":{\"builds\":{\"status\":\"DOWN\",\"downSince\":\"2026-12-09T09:30:00Z\"}}}\n\n"
	complete     = "event: complete\n\n"
	// opened is what gqlgen's transport writes first.
	opened = ":\n\n"
)

func fonderieAPI(f graph.Fonderie, log *bytes.Buffer) *API {
	l := slog.New(slog.DiscardHandler)
	if log != nil {
		l = slog.New(slog.NewTextHandler(log, nil))
	}
	return New(Config{Store: &graphtest.Store{}, Owner: owner, Routing: testRouting(), Fonderie: f, Log: l})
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
		if d != PollInterval {
			t.Errorf("ticker interval %s, want %s", d, PollInterval)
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

// maxTestWrites bounds the writes a test stream makes without the test
// reading them.
const maxTestWrites = 16

func ownerHeader() http.Header {
	h := http.Header{}
	h.Set(OwnerHeader, owner)
	return h
}

func TestBuildsSubscriptionSendsEachStateAndTheDownEvent(t *testing.T) {
	f := &feedFonderie{feed: make(chan fonderie.State)}
	a := fonderieAPI(f, nil)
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
	f.feed <- fonderie.State{Status: fonderie.Up}
	if w := d.written(); w != upEvent {
		t.Fatalf("write %q, want %q", w, upEvent)
	}
	// fonderie goes down while the stream is open: the page is told.
	f.feed <- fonderie.State{Status: fonderie.Down, DownSince: downSince}
	if w := d.written(); w != downEvent {
		t.Fatalf("write %q, want %q", w, downEvent)
	}
	if got, want := d.close(), opened+upEvent+downEvent+complete; got != want {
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
	a := fonderieAPI(&feedFonderie{feed: make(chan fonderie.State)}, nil)
	for range maxStreams {
		a.streamSlots <- struct{}{}
	}
	rec := call(a.Handler(), http.MethodPost, PathGraphQL, query(subscription), OwnerHeader+": "+owner,
		"Accept: "+contentEventStream)
	wantRefusal(t, rec, http.StatusServiceUnavailable, ErrBusy)
}

func TestBuildsSubscriptionEndsOnShutdown(t *testing.T) {
	a := fonderieAPI(&feedFonderie{feed: make(chan fonderie.State)}, nil)
	d := subscribeOn(t, a, a.Handler(), ownerHeader())
	d.idle()
	a.Shutdown()
	if got, want := d.ended(), opened+complete; got != want {
		t.Fatalf("stream %q, want %q", got, want)
	}
}

func TestBuildsSubscriptionEndsAfterItsLifetime(t *testing.T) {
	a := fonderieAPI(&feedFonderie{feed: make(chan fonderie.State)}, nil)
	d := subscribeOn(t, a, a.Handler(), ownerHeader())
	d.idle()
	for i := 1; i < lifetimeTicks; i++ {
		if !d.tick() {
			t.Fatalf("stream ended after %d ticks, want %d", i, lifetimeTicks)
		}
	}
	d.ticker.ticks <- stamp
	if got, want := d.ended(), opened+complete; got != want {
		t.Fatalf("stream %q, want %q", got, want)
	}
}

func TestBuildsSubscriptionEndsOnTokenRevocation(t *testing.T) {
	s := &graphtest.Store{}
	var log bytes.Buffer
	a, secret, _ := tokenAPI(t, s, &log)
	a.cfg.Fonderie = &feedFonderie{feed: make(chan fonderie.State)}
	a.graphql, a.graphqlStream = newGraphQL(a.cfg)
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+secret)
	d := subscribeOn(t, a, a.TokenHandler(), hdr)
	d.idle()
	if !d.tick() {
		t.Fatal("stream ended while its token holds")
	}
	if _, err := s.RevokeAPIToken(t.Context(), owner, 1); err != nil {
		t.Fatal(err)
	}
	d.ticker.ticks <- stamp
	if got, want := d.ended(), opened+complete; got != want {
		t.Fatalf("stream %q, want %q", got, want)
	}
	if !strings.Contains(log.String(), "GraphQL stream ended: its API token no longer holds") ||
		strings.Contains(log.String(), secret) {
		t.Fatalf("log %q", log.String())
	}
}

func TestBuildsOffThroughTheAPI(t *testing.T) {
	a := fonderieAPI(nil, nil)
	rec := serve(a.Handler(), http.MethodPost, PathGraphQL, owner, query(`{ builds { status } }`))
	if got, want := strings.TrimSpace(rec.Body.String()), `{"data":{"builds":{"status":"OFF"}}}`; got != want {
		t.Fatalf("answer %q, want %q", got, want)
	}
	rec = serve(a.Handler(), http.MethodPost, PathGraphQL, owner, query(`mutation { cancelBuild(id: "b-1") { outcome } }`))
	if got := rec.Body.String(); !strings.Contains(got, `"message":"fonderie is not configured"`) {
		t.Fatalf("cancel while off: %q", got)
	}
}

func TestCancelBuildUnavailableHidesItsCause(t *testing.T) {
	cause := errors.New(`Delete "http://fonderie.fonderie.svc:8080/api/v1/builds/b-1": open /var/run/secrets/fonderie/token: no such file`)
	var log bytes.Buffer
	a := fonderieAPI(&feedFonderie{err: errors.Join(fonderie.ErrUnavailable, cause)}, &log)
	rec := serve(a.Handler(), http.MethodPost, PathGraphQL, owner, query(`mutation { cancelBuild(id: "b-1") { outcome } }`))
	want := `{"errors":[{"message":"fonderie unavailable","path":["cancelBuild"]}],"data":null}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("answer %q, want %q", got, want)
	}
	if !strings.Contains(log.String(), "fonderie call failed") || !strings.Contains(log.String(), "fonderie.svc") {
		t.Errorf("log %q, want the cause logged", log.String())
	}
}

func TestCancelBuildBadIDIsTheCallersMistake(t *testing.T) {
	var log bytes.Buffer
	a := fonderieAPI(&feedFonderie{}, &log)
	rec := serve(a.Handler(), http.MethodPost, PathGraphQL, owner, query(`mutation { cancelBuild(id: "") { outcome } }`))
	if got := rec.Body.String(); !strings.Contains(got, `"message":"`+graph.ErrBadBuildID.Error()+`"`) || log.Len() != 0 {
		t.Fatalf("answer %q, log %q; want the refusal shown, nothing logged", got, log.String())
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
			a := fonderieAPI(nil, &log)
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
