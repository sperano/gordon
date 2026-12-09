package fonderie

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

var (
	downAt  = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	downAt2 = downAt.Add(time.Minute)
)

// clock returns each time in turn, then the last.
func clock(times ...time.Time) func() time.Time {
	var i atomic.Int32
	return func() time.Time {
		n := int(i.Add(1)) - 1
		return times[min(n, len(times)-1)]
	}
}

// liveFonderie serves the event stream: each connection sends snapA and
// waits for end to close, then the next sends snapB and stays open.
type liveFonderie struct {
	conns atomic.Int32
	end   chan struct{}
}

func (f *liveFonderie) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", contentEventStream)
	rc := http.NewResponseController(w)
	if f.conns.Add(1) == 1 {
		_, _ = w.Write([]byte(snapshotFrame(snapA)))
		_ = rc.Flush()
		select {
		case <-f.end:
		case <-r.Context().Done():
		}
		return
	}
	_, _ = w.Write([]byte(snapshotFrame(snapB)))
	_ = rc.Flush()
	<-r.Context().Done()
}

func next(t *testing.T, states <-chan State) State {
	t.Helper()
	st, ok := <-states
	if !ok {
		t.Fatal("watch closed")
	}
	return st
}

func TestRelaySendsDownWhileWatched(t *testing.T) {
	t.Parallel()
	f := &liveFonderie{end: make(chan struct{})}
	ts := httptest.NewServer(f)
	t.Cleanup(ts.Close)
	sleeps := make(chan time.Duration)
	c := &Client{BaseURL: ts.URL, Token: staticToken, StreamHTTP: ts.Client(),
		Sleep: func(ctx context.Context, d time.Duration) error {
			select {
			case sleeps <- d:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}}
	r := NewRelay(c, clock(downAt), nil)
	ctx, cancel := context.WithCancel(t.Context())
	states := r.Watch(ctx)
	if st := next(t, states); st.Status != Connecting || st.Snapshot != nil {
		t.Fatalf("first state %+v, want Connecting with no snapshot", st)
	}
	ran := make(chan error)
	go func() { ran <- r.Run(ctx) }()

	if st := next(t, states); st.Status != Up || !st.Snapshot.GeneratedAt.Equal(timeA) || !st.DownSince.IsZero() {
		t.Fatalf("after the first snapshot %+v, want Up at %s", st, timeA)
	}
	close(f.end) // fonderie goes away while the page watches
	st := next(t, states)
	if st.Status != Down || !st.DownSince.Equal(downAt) || !st.Snapshot.GeneratedAt.Equal(timeA) {
		t.Fatalf("after the stream ended %+v, want Down since %s keeping the snapshot", st, downAt)
	}
	if d := <-sleeps; d != MinBackoff {
		t.Errorf("reconnects after %s, want %s", d, MinBackoff)
	}
	if st := next(t, states); st.Status != Up || !st.Snapshot.GeneratedAt.Equal(timeB) || !st.DownSince.IsZero() {
		t.Fatalf("after reconnecting %+v, want Up at %s", st, timeB)
	}
	cancel()
	if err := <-ran; err != nil {
		t.Errorf("Run = %v, want nil once its context ended", err)
	}
	for st := range states {
		t.Errorf("state %+v after the watch's context ended", st)
	}
}

func TestRelayStaysDownSinceTheFirstFailure(t *testing.T) {
	t.Parallel()
	r := NewRelay(&Client{}, clock(downAt, downAt2), nil)
	r.fail(errDial)
	r.fail(errDial)
	if st := r.current(); st.Status != Down || !st.DownSince.Equal(downAt) || st.Snapshot != nil {
		t.Errorf("state %+v, want Down since the first failure, %s", st, downAt)
	}
}

func TestRelayWatchGetsTheLatestNotABacklog(t *testing.T) {
	t.Parallel()
	r := NewRelay(&Client{}, clock(downAt), nil)
	states := r.Watch(t.Context())
	next(t, states)
	r.record(Snapshot{GeneratedAt: timeA, Queues: []Queue{}})
	r.fail(errDial)
	r.record(Snapshot{GeneratedAt: timeB, Queues: []Queue{}})
	// The watcher may have woken at the first change and hold one state
	// already read (Up at timeA or Down); the one after is the latest.
	st := next(t, states)
	if st.Status != Up || !st.Snapshot.GeneratedAt.Equal(timeB) {
		if st.Status == Connecting {
			t.Fatalf("state %+v, want one read after a change", st)
		}
		st = next(t, states)
	}
	if st.Status != Up || !st.Snapshot.GeneratedAt.Equal(timeB) {
		t.Errorf("state %+v, want the latest by the second: Up at %s", st, timeB)
	}
}

func TestRelayRunRefusesABadURL(t *testing.T) {
	t.Parallel()
	r := NewRelay(&Client{BaseURL: "ftp://fonderie", Token: staticToken}, clock(downAt), nil)
	if err := r.Run(t.Context()); err == nil || err.Error() != `fonderie URL "ftp://fonderie": want http(s)://host` {
		t.Errorf("Run = %v, want the URL refused", err)
	}
	if st := r.current(); st.Status != Down || !st.DownSince.Equal(downAt) {
		t.Errorf("state %+v, want Down", st)
	}
}

func TestRelayStateReadsTheQueuesWhileConnecting(t *testing.T) {
	t.Parallel()
	c, reqs := fakeAnswer(t, http.StatusOK, snapA)
	r := NewRelay(c, clock(downAt), nil)
	st := r.State(t.Context())
	if st.Status != Up || !st.Snapshot.GeneratedAt.Equal(timeA) {
		t.Fatalf("State = %+v, want Up at %s", st, timeA)
	}
	if got := <-reqs; got.path != queuesPath {
		t.Errorf("read %s, want %s", got.path, queuesPath)
	}
	if st := r.State(t.Context()); st.Status != Up || len(reqs) != 0 {
		t.Errorf("second State = %+v after %d more reads, want Up without a read", st, len(reqs))
	}
}

func TestRelayStateReadFailureIsDown(t *testing.T) {
	t.Parallel()
	c, _ := fakeAnswer(t, http.StatusUnauthorized, `{"error":"unauthorized"}`)
	r := NewRelay(c, clock(downAt), nil)
	if st := r.State(t.Context()); st.Status != Down || !st.DownSince.Equal(downAt) || st.Snapshot != nil {
		t.Errorf("State = %+v, want Down since %s", st, downAt)
	}
}

func TestRelayStateCutShortChangesNothing(t *testing.T) {
	t.Parallel()
	c, _ := fakeAnswer(t, http.StatusOK, snapA)
	c.HTTP = &http.Client{Transport: failingTransport{}}
	r := NewRelay(c, clock(downAt), nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if st := r.State(ctx); st.Status != Connecting {
		t.Errorf("State = %+v, want still Connecting", st)
	}
}

func TestRelayStateReadLosesToTheStream(t *testing.T) {
	t.Parallel()
	c, _ := fakeAnswer(t, http.StatusOK, snapA)
	r := NewRelay(c, clock(downAt), nil)
	// The stream delivers while the read is under way: its snapshot is
	// newer, and the read's answer is dropped.
	c.Token = func() (string, error) {
		r.record(Snapshot{GeneratedAt: timeB, Queues: []Queue{}})
		return testToken, nil
	}
	if st := r.State(t.Context()); st.Status != Up || !st.Snapshot.GeneratedAt.Equal(timeB) {
		t.Errorf("State = %+v, want the stream's snapshot at %s", st, timeB)
	}
	// Nor does a failed read make a relay the stream made Up meanwhile
	// Down.
	r2 := NewRelay(c, clock(downAt), nil)
	c.Token = func() (string, error) {
		r2.record(Snapshot{GeneratedAt: timeB, Queues: []Queue{}})
		return "", errors.New("no token")
	}
	if st := r2.State(t.Context()); st.Status != Up || !st.Snapshot.GeneratedAt.Equal(timeB) {
		t.Errorf("State = %+v, want still Up at %s", st, timeB)
	}
}

func TestRelayCancelCallsFonderie(t *testing.T) {
	t.Parallel()
	c, reqs := fakeAnswer(t, http.StatusNotFound, `{"error":"build not found"}`)
	got, err := NewRelay(c, nil, nil).Cancel(t.Context(), "b-1", "eric")
	if err != nil || got.Outcome != NotFound || got.Message != "build not found" {
		t.Errorf("Cancel = %+v, %v; want NotFound", got, err)
	}
	if r := <-reqs; r.method != http.MethodDelete || r.path != buildsPath+"b-1" {
		t.Errorf("request %+v", r)
	}
}
