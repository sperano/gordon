package webapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

// contentEventStream is what a client accepts to get a GraphQL stream.
const contentEventStream = "text/event-stream"

// wantsStream reports whether r asks for server-sent events (gqlgen's
// transport.SSE takes such a request).
func wantsStream(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), contentEventStream)
}

// subscribe serves a GraphQL operation over server-sent events (the
// builds subscription), holding one of the maxStreams stream slots
// rather than a query's, without the query timeout: it lasts until the
// client goes, StreamLifetime passes, the API shuts down, or an API
// token that opened it no longer holds (checked every
// TokenRecheckInterval),
// and then ends with gqlgen's `event: complete`.
func (a *API) subscribe(w http.ResponseWriter, r *http.Request) {
	if !a.acquireStream(w, RouteGraphQLStream) {
		return
	}
	defer a.releaseStream()
	ctx, cancel := context.WithCancel(r.Context())
	guarded := make(chan struct{})
	go func() {
		defer close(guarded)
		a.guardStream(ctx, cancel)
	}()
	defer func() {
		cancel()
		<-guarded
	}()
	r = r.WithContext(ctx)
	r.Body = http.MaxBytesReader(w, r.Body, MaxQueryBytes)
	w.Header().Set("X-Accel-Buffering", "no")
	g := &streamGuard{}
	a.graphqlStream.ServeHTTP(deadlineWriter{ResponseWriter: w, rc: http.NewResponseController(w), g: g}, r)
	// gqlgen's keep-alive goroutine outlives ServeHTTP: stop it, then
	// shut w to it before net/http releases w.
	cancel()
	g.close()
	if a.streamShut != nil {
		a.streamShut()
	}
}

// guardTicks are the token checks a GraphQL stream makes over its
// lifetime.
var guardTicks = int(StreamLifetime / TokenRecheckInterval)

// guardStream cancels a stream once StreamLifetime passed, the API shut
// down or its token no longer holds; it returns when ctx ends.
func (a *API) guardStream(ctx context.Context, cancel context.CancelFunc) {
	defer cancel()
	t := a.newTicker(TokenRecheckInterval)
	defer t.Stop()
	for ticks := 0; ticks < guardTicks; ticks++ {
		select {
		case <-ctx.Done():
			return
		case <-a.done:
			return
		case <-t.C():
		}
		if err := a.stillHolds(ctx, streamReadTimeout); err != nil {
			return
		}
	}
}

// stillHolds checks the stream's token again, within timeout; a failure is
// logged, a check timing out included, but not one cut short by the
// stream ending (client gone or shutdown).
func (a *API) stillHolds(parent context.Context, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	err := stillAuthorized(ctx)
	switch {
	case err == nil, parent.Err() != nil:
	case errors.Is(err, errTokenEnded):
		a.cfg.Log.Info("GraphQL stream ended: its API token no longer holds")
	default:
		a.cfg.Log.Warn("GraphQL stream token check failed", "error", err)
	}
	return err
}

// errStreamClosed is what a write to a GraphQL stream answers once its
// handler returned.
var errStreamClosed = errors.New("webapi: GraphQL stream closed")

// streamGuard shuts a stream's writer once its handler returns: gqlgen's
// transport.SSE leaves its keep-alive goroutine running after ServeHTTP,
// and a ping it writes or flushes then reaches a writer net/http has
// released (a nil bufio.Writer, a panic).
type streamGuard struct {
	mu     sync.Mutex
	closed bool
}

// close shuts the writer, after any write or flush in progress.
func (g *streamGuard) close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
}

// deadlineWriter extends the write deadline before each write, within
// streamWriteTimeout: the server's write timeout would otherwise end a
// long stream, and a client that stopped reading ends it. Once its guard
// is closed it writes and flushes nothing.
type deadlineWriter struct {
	http.ResponseWriter
	rc *http.ResponseController
	g  *streamGuard
}

func (d deadlineWriter) Write(b []byte) (int, error) {
	d.g.mu.Lock()
	defer d.g.mu.Unlock()
	if d.g.closed {
		return 0, errStreamClosed
	}
	d.rc.SetWriteDeadline(time.Now().Add(streamWriteTimeout)) //nolint:errcheck // not every writer supports it
	return d.ResponseWriter.Write(b)
}

// Flush flushes the stream (gqlgen's transport needs an http.Flusher).
func (d deadlineWriter) Flush() {
	d.g.mu.Lock()
	defer d.g.mu.Unlock()
	if !d.g.closed {
		d.rc.Flush() //nolint:errcheck // a failed flush shows at the next write
	}
}

func (d deadlineWriter) Unwrap() http.ResponseWriter { return d.ResponseWriter }
