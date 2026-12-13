// Package webtiming times the web mode's requests: a duration histogram
// by route, method and status class for the short requests, a count of
// the event streams (long by design, so kept out of the histogram), and
// a log line for every short request slower than a threshold, naming the
// GraphQL operation when there is one (SetOperation).
package webtiming

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// DefaultSlow is the slow-request threshold when the deployment sets
// none: the gateway's tail starts at a second.
const DefaultSlow = time.Second

// SlowMessage is the slow-request log line's message.
const SlowMessage = "slow web request"

// Methods are the method label values; any other method is Other.
var Methods = []string{http.MethodGet, http.MethodHead, http.MethodPost}

// Other is the method label of a method outside Methods, and the status
// label of a status outside 100-599.
const Other = "other"

// statusClasses are the status label values, by the status's hundreds.
var statusClasses = []string{"1xx", "2xx", "3xx", "4xx", "5xx"}

// Classify names a request's route (a value from a fixed set) and
// whether it is a long-lived event stream.
type Classify func(r *http.Request) (route string, stream bool)

// Timer times the requests of the handlers it wraps.
type Timer struct {
	// Requests observes each short request's duration, in seconds, by
	// route, method and status class.
	Requests *prometheus.HistogramVec
	// Streams counts the event streams that ended, by route and status
	// class; StreamsOpen is how many are open, by route.
	Streams     *prometheus.CounterVec
	StreamsOpen *prometheus.GaugeVec
	// Slow is the duration from which a short request is logged; zero
	// or less logs none.
	Slow     time.Duration
	Log      *slog.Logger
	Classify Classify
	// Now is the clock (time.Now when nil).
	Now func() time.Time
}

// Wrap is next timed.
func (t *Timer) Wrap(next http.Handler) http.Handler {
	now := t.Now
	if now == nil {
		now = time.Now
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route, stream := t.Classify(r)
		rec := &recorder{ResponseWriter: w}
		if stream {
			// Deferred, so a panicking handler (net/http recovers it)
			// still closes its stream.
			t.StreamsOpen.WithLabelValues(route).Inc()
			defer t.endStream(route, rec)
			next.ServeHTTP(rec, r)
			return
		}
		op := new(operation)
		start := now()
		next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), operationKey{}, op)))
		elapsed := now().Sub(start)
		status := rec.code()
		t.Requests.WithLabelValues(route, method(r.Method), statusClass(status)).Observe(elapsed.Seconds())
		if t.Slow > 0 && elapsed >= t.Slow {
			t.logSlow(r, route, status, elapsed, op)
		}
	})
}

// endStream counts route's stream, answered as rec, as ended.
func (t *Timer) endStream(route string, rec *recorder) {
	t.StreamsOpen.WithLabelValues(route).Dec()
	t.Streams.WithLabelValues(route, statusClass(rec.code())).Inc()
}

// logSlow logs a slow request: its route, method, status and duration,
// and its GraphQL operation when one was recorded.
func (t *Timer) logSlow(r *http.Request, route string, status int, elapsed time.Duration, op *operation) {
	attrs := []any{"route", route, "method", method(r.Method), "status", status, "duration", elapsed}
	if name := op.name.Load(); name != nil {
		attrs = append(attrs, "operation", *name)
	}
	t.Log.Warn(SlowMessage, attrs...)
}

// Anonymous is the operation logged for a GraphQL operation without a
// name.
const Anonymous = "(anonymous)"

// operation holds the GraphQL operation a request ran, set by the
// handler (SetOperation) and read by the Timer once it returned.
type operation struct{ name atomic.Pointer[string] }

type operationKey struct{}

// SetOperation records name as the GraphQL operation of the timed
// request ctx belongs to (Anonymous when ""); without a Timer it does
// nothing.
func SetOperation(ctx context.Context, name string) {
	op, ok := ctx.Value(operationKey{}).(*operation)
	if !ok {
		return
	}
	if name == "" {
		name = Anonymous
	}
	op.name.Store(&name)
}

// method is m as a method label: one of Methods, else Other.
func method(m string) string {
	for _, v := range Methods {
		if m == v {
			return v
		}
	}
	return Other
}

// statusClass is status's class label ("2xx", ...); a status outside
// 100-599 (none: net/http refuses them) is Other.
func statusClass(status int) string {
	i := status/100 - 1
	if i < 0 || i >= len(statusClasses) {
		return Other
	}
	return statusClasses[i]
}

// recorder records the status of the response it writes. It unwraps to
// the server's writer, so http.ResponseController reaches its deadlines.
type recorder struct {
	http.ResponseWriter
	status int
}

// WriteHeader records code: the first final status written.
func (r *recorder) WriteHeader(code int) {
	if r.status == 0 && code >= http.StatusOK {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

// Write records 200 when no status was written before.
func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

// Flush flushes the server's writer (gqlgen's event streams need an
// http.Flusher).
func (r *recorder) Flush() {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	http.NewResponseController(r.ResponseWriter).Flush() //nolint:errcheck // a failed flush shows at the next write
}

// Unwrap is the server's writer, for http.ResponseController.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// code is the status answered: 200 when the handler wrote nothing.
func (r *recorder) code() int {
	if r.status == 0 {
		return http.StatusOK
	}
	return r.status
}
