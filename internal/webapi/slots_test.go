package webapi

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/fonderie"
	"github.com/sperano/gordon/internal/graph/graphtest"
)

// releaseBound bounds the wait for a handler to return once its client
// went: a failure bound, not a pace.
const releaseBound = 5 * time.Second

// stillTicker never ticks: a stream on it writes nothing after its
// opening, keepalives included.
type stillTicker struct{ c chan time.Time }

func (s stillTicker) C() <-chan time.Time { return s.c }
func (stillTicker) Stop()                 {}

// served is a real server of a's Handler whose handlers each tell
// returned once they return.
type served struct {
	srv      *httptest.Server
	returned chan struct{}
}

func serveReal(t *testing.T, a *API) served {
	t.Helper()
	a.newTicker = func(time.Duration) ticker { return stillTicker{c: make(chan time.Time)} }
	s := served{returned: make(chan struct{}, 1)}
	h := a.Handler()
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() { s.returned <- struct{}{} }()
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

// dropAfter sends req, reads its stream up to and including the line
// want, then drops the connection as a client or gateway going away.
func (s served) dropAfter(t *testing.T, req *http.Request, want string) {
	t.Helper()
	ctx, cancel := context.WithCancel(req.Context())
	res, err := s.srv.Client().Do(req.WithContext(ctx))
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		cancel()
		t.Fatalf("status %d, want 200", res.StatusCode)
	}
	lines := bufio.NewScanner(res.Body)
	for lines.Scan() {
		if lines.Text() == want {
			break
		}
	}
	cancel()
	res.Body.Close()
}

// wantReleased waits for the handler to return, then wants every stream
// slot free.
func (s served) wantReleased(t *testing.T, a *API) {
	t.Helper()
	select {
	case <-s.returned:
	case <-time.After(releaseBound):
		t.Fatal("the stream's handler did not return once its client went")
	}
	if n := len(a.streamSlots); n != 0 {
		t.Fatalf("%d stream slots held, want 0", n)
	}
}

func TestTaskStreamFreesItsSlotOnceItsClientGoes(t *testing.T) {
	a := newAPI(streamStore(), nil)
	s := serveReal(t, a)
	req, _ := http.NewRequest(http.MethodGet, s.srv.URL+"/api/tasks/1/events", nil)
	req.Header.Set(OwnerHeader, owner)
	s.dropAfter(t, req, "event: "+EventTask)
	s.wantReleased(t, a)
}

func TestBuildsSubscriptionFreesItsSlotOnceItsClientGoes(t *testing.T) {
	a := fonderieAPI(&feedFonderie{feed: make(chan fonderie.State)}, nil)
	s := serveReal(t, a)
	req, _ := http.NewRequest(http.MethodPost, s.srv.URL+PathGraphQL, strings.NewReader(query(subscription)))
	req.Header = ownerHeader()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", contentEventStream)
	s.dropAfter(t, req, ":")
	s.wantReleased(t, a)
}

func TestRefusedStreamsAreToldByRoute(t *testing.T) {
	var refused []string
	a := New(Config{Store: &graphtest.Store{}, Owner: owner, Routing: testRouting(),
		Fonderie:      &feedFonderie{feed: make(chan fonderie.State)},
		StreamRefused: func(route string) { refused = append(refused, route) }})
	for range maxStreams {
		a.streamSlots <- struct{}{}
	}
	wantRefusal(t, serve(a.Handler(), http.MethodGet, "/api/tasks/1/events", owner, ""),
		http.StatusServiceUnavailable, ErrBusy)
	req := httptest.NewRequest(http.MethodPost, PathGraphQL, strings.NewReader(query(subscription)))
	req.Header = ownerHeader()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", contentEventStream)
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)
	wantRefusal(t, rec, http.StatusServiceUnavailable, ErrBusy)
	if want := []string{RouteTaskEvents, RouteGraphQLStream}; !slices.Equal(refused, want) {
		t.Fatalf("refused %q, want %q", refused, want)
	}
}

func TestAStreamWithASlotIsNotTold(t *testing.T) {
	var refused []string
	a := New(Config{Store: streamStore(), Owner: owner, Routing: testRouting(),
		StreamRefused: func(route string) { refused = append(refused, route) }})
	d := open(t, a, "/api/tasks/1/events", "")
	if !d.idle() {
		t.Fatal("stream ended")
	}
	d.close()
	if len(refused) != 0 {
		t.Fatalf("refused %q, want none", refused)
	}
}
