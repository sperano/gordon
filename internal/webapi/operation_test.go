package webapi

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/webtiming"
)

// timedSlow logs every request: the test clock moves past it at each
// reading.
const timedSlow = time.Second

// timed is the API's handler timed, every request slow, logging to the
// returned buffer.
func timed(t *testing.T) (http.Handler, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	at := time.Unix(0, 0)
	s := &graphtest.Store{Views: []store.TaskView{taskView(1, store.StatusRunning)}}
	tm := &webtiming.Timer{
		Requests: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "requests"},
			[]string{"route", "method", "status"}),
		Streams:     prometheus.NewCounterVec(prometheus.CounterOpts{Name: "streams"}, []string{"route", "status"}),
		StreamsOpen: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "open"}, []string{"route"}),
		Slow:        timedSlow,
		Log:         slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{ReplaceAttr: noTime})),
		Classify:    Route,
		Now: func() time.Time {
			at = at.Add(timedSlow)
			return at
		},
	}
	return tm.Wrap(newAPI(s, nil).Handler()), &buf
}

// loggedOperation is the operation the slow-request line names, "" when
// it names none.
func loggedOperation(t *testing.T, buf *bytes.Buffer) string {
	t.Helper()
	var line struct {
		Msg       string `json:"msg"`
		Route     string `json:"route"`
		Operation string `json:"operation"`
	}
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("log %q: %v", buf.String(), err)
	}
	if line.Msg != webtiming.SlowMessage || line.Route != RouteGraphQL {
		t.Fatalf("log %q, want a slow %s request", buf.String(), RouteGraphQL)
	}
	return line.Operation
}

func TestGraphQLOperationIsLoggedWhenSlow(t *testing.T) {
	cases := []struct{ name, query, want string }{
		{"named", `query Board { task(id: 1) { id } }`, "Board"},
		{"anonymous", `{ task(id: 1) { id } }`, webtiming.Anonymous},
		{"unparsable", `query Board {`, ""},
	}
	for _, c := range cases {
		h, buf := timed(t)
		serve(h, http.MethodPost, PathGraphQL, owner, query(c.query))
		if got := loggedOperation(t, buf); got != c.want {
			t.Errorf("%s: operation %q, want %q", c.name, got, c.want)
		}
		if strings.Count(buf.String(), "\n") != 1 {
			t.Errorf("%s: log %q, want one line", c.name, buf.String())
		}
	}
}
