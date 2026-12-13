package webtiming

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	dto "github.com/prometheus/client_model/go"
)

// tick is how far the test clock moves at each reading.
const tick = 1500 * time.Millisecond

// newTimer is a Timer with fresh collectors, logging to the returned
// buffer (as JSON, without the time), its clock moving tick per
// reading, every request route "graphql" and a stream when stream.
func newTimer(slow time.Duration, stream bool) (*Timer, *bytes.Buffer) {
	var buf bytes.Buffer
	noTime := func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}
	at := time.Unix(0, 0)
	return &Timer{
		Requests: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "requests"},
			[]string{"route", "method", "status"}),
		Streams:     prometheus.NewCounterVec(prometheus.CounterOpts{Name: "streams"}, []string{"route", "status"}),
		StreamsOpen: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "open"}, []string{"route"}),
		Slow:        slow,
		Log:         slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{ReplaceAttr: noTime})),
		Classify:    func(*http.Request) (string, bool) { return "graphql", stream },
		Now: func() time.Time {
			at = at.Add(tick)
			return at
		},
	}, &buf
}

// observed is the sample count and sum of h's series of labels.
func observed(t *testing.T, h *prometheus.HistogramVec, labels ...string) (uint64, float64) {
	t.Helper()
	var m dto.Metric
	if err := h.WithLabelValues(labels...).(prometheus.Metric).Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetHistogram().GetSampleCount(), m.GetHistogram().GetSampleSum()
}

func do(h http.Handler, method string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, "/api/graphql", nil))
	return rec
}

func TestSlowRequestIsObservedAndLoggedWithItsOperation(t *testing.T) {
	tm, buf := newTimer(time.Second, false)
	do(tm.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		SetOperation(r.Context(), "Board")
		w.WriteHeader(http.StatusTeapot)
	})), http.MethodPost)
	if n, sum := observed(t, tm.Requests, "graphql", "POST", "4xx"); n != 1 || sum != tick.Seconds() {
		t.Errorf("observed %d requests summing %vs, want 1 of %vs", n, sum, tick.Seconds())
	}
	want := `{"level":"WARN","msg":"slow web request","route":"graphql","method":"POST","status":418,` +
		`"duration":1500000000,"operation":"Board"}`
	if got := strings.TrimSpace(buf.String()); got != want {
		t.Errorf("log %s, want %s", got, want)
	}
}

func TestAnonymousOperationIsLoggedAsSuch(t *testing.T) {
	tm, buf := newTimer(time.Second, false)
	do(tm.Wrap(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		SetOperation(r.Context(), "")
	})), http.MethodPost)
	if got := buf.String(); !strings.Contains(got, `"operation":"(anonymous)"`) {
		t.Errorf("log %s, want operation (anonymous)", got)
	}
}

func TestRequestWithoutOperationLogsNone(t *testing.T) {
	tm, buf := newTimer(time.Second, false)
	do(tm.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})), http.MethodGet)
	want := `{"level":"WARN","msg":"slow web request","route":"graphql","method":"GET","status":200,` +
		`"duration":1500000000}`
	if got := strings.TrimSpace(buf.String()); got != want {
		t.Errorf("log %s, want %s", got, want)
	}
}

func TestRequestAtTheThresholdIsLogged(t *testing.T) {
	tm, buf := newTimer(tick, false)
	do(tm.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})), http.MethodGet)
	want := `{"level":"WARN","msg":"slow web request","route":"graphql","method":"GET","status":200,` +
		`"duration":1500000000}`
	if got := strings.TrimSpace(buf.String()); got != want {
		t.Errorf("log %s, want %s", got, want)
	}
}

func TestFastRequestIsObservedNotLogged(t *testing.T) {
	for _, slow := range []time.Duration{tick + time.Nanosecond, 0} {
		tm, buf := newTimer(slow, false)
		do(tm.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte("ok")) //nolint:errcheck // recorder
		})), http.MethodGet)
		if n, _ := observed(t, tm.Requests, "graphql", "GET", "2xx"); n != 1 {
			t.Errorf("slow %v: observed %d requests, want 1", slow, n)
		}
		if buf.Len() != 0 {
			t.Errorf("slow %v: log %s, want none", slow, buf.String())
		}
	}
}

func TestStatusAndMethodLabels(t *testing.T) {
	cases := []struct {
		name, method, wantMethod, wantStatus string
		handler                              http.HandlerFunc
	}{
		{"nothing written", http.MethodHead, "HEAD", "2xx", func(http.ResponseWriter, *http.Request) {}},
		{"informational first", http.MethodGet, "GET", "5xx", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			w.WriteHeader(http.StatusServiceUnavailable)
		}},
		{"redirect", "PUT", Other, "3xx", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusFound)
		}},
		{"flush first", http.MethodPost, "POST", "2xx", func(w http.ResponseWriter, _ *http.Request) {
			w.(http.Flusher).Flush()
			w.WriteHeader(http.StatusNotFound) // superfluous: the answer is already 200
		}},
	}
	for _, c := range cases {
		tm, _ := newTimer(0, false)
		do(tm.Wrap(c.handler), c.method)
		if n, _ := observed(t, tm.Requests, "graphql", c.wantMethod, c.wantStatus); n != 1 {
			t.Errorf("%s: no request observed as %s %s", c.name, c.wantMethod, c.wantStatus)
		}
	}
}

func TestStreamIsCountedNotObservedNorLogged(t *testing.T) {
	tm, buf := newTimer(time.Second, true)
	var openDuring float64
	do(tm.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		openDuring = testutil.ToFloat64(tm.StreamsOpen.WithLabelValues("graphql"))
		w.Write([]byte("event: next\n\n")) //nolint:errcheck // recorder
	})), http.MethodPost)
	if openDuring != 1 {
		t.Errorf("open streams during the stream = %v, want 1", openDuring)
	}
	if got := testutil.ToFloat64(tm.StreamsOpen.WithLabelValues("graphql")); got != 0 {
		t.Errorf("open streams after = %v, want 0", got)
	}
	if got := testutil.ToFloat64(tm.Streams.WithLabelValues("graphql", "2xx")); got != 1 {
		t.Errorf("streams ended = %v, want 1", got)
	}
	if got := testutil.CollectAndCount(tm.Requests); got != 0 {
		t.Errorf("request series = %d, want none", got)
	}
	if buf.Len() != 0 {
		t.Errorf("log %s, want none", buf.String())
	}
}

func TestPanickingStreamIsClosed(t *testing.T) {
	tm, _ := newTimer(time.Second, true)
	h := tm.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		panic(http.ErrAbortHandler)
	}))
	func() {
		defer func() {
			if got := recover(); got != http.ErrAbortHandler {
				t.Errorf("recovered %v, want the handler's panic", got)
			}
		}()
		do(h, http.MethodPost)
	}()
	if got := testutil.ToFloat64(tm.StreamsOpen.WithLabelValues("graphql")); got != 0 {
		t.Errorf("open streams after the panic = %v, want 0", got)
	}
	if got := testutil.ToFloat64(tm.Streams.WithLabelValues("graphql", "5xx")); got != 1 {
		t.Errorf("streams ended = %v, want 1", got)
	}
}

// deadlineWriter is a recorder with a write deadline, as the server's
// writer has.
type deadlineWriter struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (d *deadlineWriter) SetWriteDeadline(t time.Time) error {
	d.deadline = t
	return nil
}

func TestFlushAndDeadlinesReachTheServersWriter(t *testing.T) {
	tm, _ := newTimer(0, true)
	w := &deadlineWriter{ResponseRecorder: httptest.NewRecorder()}
	want := time.Unix(42, 0)
	var deadlineErr error
	tm.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		deadlineErr = http.NewResponseController(w).SetWriteDeadline(want)
		w.(http.Flusher).Flush()
	})).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/graphql", nil))
	if !w.Flushed {
		t.Error("the server's writer was not flushed")
	}
	if deadlineErr != nil || !w.deadline.Equal(want) {
		t.Errorf("SetWriteDeadline = %v, deadline %v, want nil and %v", deadlineErr, w.deadline, want)
	}
}

func TestSetOperationWithoutTimerDoesNothing(t *testing.T) {
	SetOperation(context.Background(), "Board") // must not panic
}

func TestStatusClassOutOfRangeIsOther(t *testing.T) {
	for _, s := range []int{0, 99, 600} {
		if got := statusClass(s); got != Other {
			t.Errorf("statusClass(%d) = %q, want %q", s, got, Other)
		}
	}
}
