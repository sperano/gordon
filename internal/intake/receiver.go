// Package intake is Gordon's webhook receiver. A delivery is answered
// 2xx only once it is verified and stored: the receiver checks the
// method, the declared length against the source's cap (before reading),
// waits for a bounded slot and the declared length out of the in-flight
// byte budget, reads the body under the request deadline into a buffer
// that grows as bytes arrive,
// verifies the source's signature, parses the delivery keys, and commits
// the row. A store failure answers 503 so the sender retries; a
// redelivery of a stored delivery answers 200 without a second row.
package intake

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/sperano/gordon/internal/auth"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/store"
)

// Path is the unversioned webhook route; {source} is a source name (github,
// image-build, alertmanager; any other, vikunja included, is refused as an
// unknown source). PathV1 is the versioned route that replaces it. The
// receiver serves both (app.Receiver registers each on the same handler) so
// a sender's already-configured webhook URL keeps working until it moves to
// PathV1; nothing in this repository can update that sender-side
// configuration itself.
const (
	Path   = "/webhook/{source}"
	PathV1 = "/v1/webhook/{source}"
)

// Results of the intake metric.
const (
	ResultAccepted    = "accepted"
	ResultDuplicate   = "duplicate"
	ResultIgnored     = "ignored"
	ResultRejected    = "rejected"
	ResultUnavailable = "unavailable"
)

// Reasons of a request not accepted, beyond the auth ones.
const (
	ReasonMethod      = "method-not-allowed"
	ReasonLength      = "length-required"
	ReasonTimeout     = "timeout"
	ReasonIncomplete  = "incomplete-body"
	ReasonBusy        = "busy"
	ReasonStore       = "store-unavailable"
	ReasonMalformed   = "malformed"
	ReasonUnsupported = "unsupported-event"
	ReasonUnknown     = "unknown-source"
	ReasonTooLarge    = "body-too-large"
)

var reasons = []string{"", ReasonMethod, ReasonLength, ReasonTimeout, ReasonIncomplete, ReasonBusy, ReasonStore,
	ReasonMalformed, ReasonUnsupported, ReasonUnknown, ReasonTooLarge, "signature-missing", "signature-invalid",
	ReasonNoAlerts}

// keptHeaders are the headers a stored delivery keeps: what parsing needs.
var keptHeaders = []string{event.GitHubEventHeader, event.GitHubDeliveryHeader}

// authHeaders are the headers a source authenticates with, read for the
// check and never stored.
var authHeaders = []string{auth.GitHubHeader, auth.DispatchHeader, auth.BearerHeader}

// Inbox persists a verified delivery.
type Inbox interface {
	Accept(ctx context.Context, d store.Delivery) (id int64, dup bool, err error)
}

// Receiver answers webhook deliveries.
type Receiver struct {
	Inbox Inbox
	// Keys returns the current signing keys (re-read so a rotated key
	// file takes effect without a restart).
	Keys  func() auth.Keys
	Slots *Slots
	// Proxies are the trusted proxies whose X-Forwarded-For names the
	// client a request's slot is charged to.
	Proxies Proxies
	Metrics *metrics.Metrics
	Log     *slog.Logger
	// Deadline bounds the whole request: waiting for a slot and reading
	// the body.
	Deadline time.Duration
}

// answer is a request's outcome.
type answer struct {
	status int
	result string
	reason string
	text   string
}

func reject(status int, reason string) answer {
	return answer{status: status, result: ResultRejected, reason: reason, text: reason}
}

// ServeHTTP handles POST /webhook/{source} and POST /v1/webhook/{source}.
func (rc *Receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	source := event.Source(r.PathValue("source"))
	log := rc.Log.With(logging.KeySource, string(source))
	a, d, id := rc.receive(r, source)
	rc.Metrics.Intake.WithLabelValues(metrics.Bound(string(source), metrics.Sources), a.result,
		metrics.Bound(a.reason, reasons)).Inc()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if a.status == http.StatusMethodNotAllowed {
		w.Header().Set("Allow", http.MethodPost)
	}
	w.WriteHeader(a.status)
	io.WriteString(w, a.text+"\n") //nolint:errcheck // the client may be gone
	attrs := []any{"result", a.result, "status", a.status, logging.KeyDelivery, d.DeliveryKey,
		logging.KeyRequest, d.RequestKey, logging.KeyKind, string(d.Kind), "bytes", len(d.Body), "peer", rc.Proxies.Peer(r)}
	if a.reason != "" {
		attrs = append(attrs, "reason", a.reason)
	}
	if id != 0 {
		attrs = append(attrs, logging.KeyInbox, id)
	}
	level := slog.LevelInfo
	if a.result == ResultUnavailable {
		level = slog.LevelWarn
	}
	log.Log(r.Context(), level, "delivery", attrs...)
}

func (rc *Receiver) receive(r *http.Request, source event.Source) (answer, store.Delivery, int64) {
	maxBytes, known := auth.MaxBodyBytes(source)
	switch {
	case !known:
		return reject(http.StatusNotFound, ReasonUnknown), store.Delivery{}, 0
	case r.Method != http.MethodPost:
		return reject(http.StatusMethodNotAllowed, ReasonMethod), store.Delivery{}, 0
	case r.ContentLength < 0:
		return reject(http.StatusLengthRequired, ReasonLength), store.Delivery{}, 0
	case r.ContentLength > int64(maxBytes):
		return reject(http.StatusRequestEntityTooLarge, ReasonTooLarge), store.Delivery{}, 0
	}
	ctx, cancel := context.WithTimeout(r.Context(), rc.Deadline)
	defer cancel()
	client := rc.Proxies.Client(r)
	if !rc.Slots.Acquire(ctx, client, r.ContentLength) {
		return answer{http.StatusServiceUnavailable, ResultUnavailable, ReasonBusy, "busy"}, store.Delivery{}, 0
	}
	defer rc.Slots.Release(client, r.ContentLength)
	body, a, ok := readBody(ctx, r)
	if !ok {
		return a, store.Delivery{}, 0
	}
	return rc.store(ctx, r, source, body)
}

// readBody reads exactly the declared Content-Length; the server's read
// timeout and ctx bound the time it may take.
func readBody(ctx context.Context, r *http.Request) ([]byte, answer, bool) {
	type read struct {
		body []byte
		err  error
	}
	done := make(chan read, 1)
	go func() {
		body, err := readExactly(r.Body, r.ContentLength)
		done <- read{body, err}
	}()
	select {
	case got := <-done:
		switch err := got.err; {
		case err == nil:
			return got.body, answer{}, true
		case errors.Is(err, os.ErrDeadlineExceeded):
			return nil, reject(http.StatusRequestTimeout, ReasonTimeout), false
		default:
			return nil, reject(http.StatusBadRequest, ReasonIncomplete), false
		}
	case <-ctx.Done():
		// The handler returning closes the body, which ends the read.
		return nil, reject(http.StatusRequestTimeout, ReasonTimeout), false
	}
}

// initialBodyBuffer is the buffer a body read starts with; it doubles
// as bytes arrive, up to the declared length.
const initialBodyBuffer = 4 << 10

// readExactly reads n bytes from body into a buffer that grows as they
// arrive, so a declared length costs memory only once its bytes came;
// io.ErrUnexpectedEOF when body ends first. It never reads past n.
func readExactly(body io.Reader, n int64) ([]byte, error) {
	buf := make([]byte, 0, min(n, initialBodyBuffer))
	for int64(len(buf)) < n {
		if len(buf) == cap(buf) {
			buf = grow(buf, n)
		}
		m, err := body.Read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+m]
		switch {
		case int64(len(buf)) == n:
			return buf, nil
		case errors.Is(err, io.EOF):
			return buf, io.ErrUnexpectedEOF
		case err != nil:
			return buf, err
		}
	}
	return buf, nil
}

// grow doubles buf's capacity, never past n: append's growth rounds
// up, and the byte budget counts only the declared length.
func grow(buf []byte, n int64) []byte {
	grown := make([]byte, len(buf), min(2*int64(cap(buf)), n))
	copy(grown, buf)
	return grown
}

func (rc *Receiver) store(ctx context.Context, r *http.Request, source event.Source, body []byte) (answer, store.Delivery, int64) {
	d := event.Delivery{Source: source, Headers: map[string]string{}, Body: body}
	for _, h := range keptHeaders {
		if v := r.Header.Get(h); v != "" {
			d.Headers[h] = v
		}
	}
	for _, h := range authHeaders {
		if v := r.Header.Get(h); v != "" {
			d.Headers[h] = v
		}
	}
	err := rc.Keys().Verify(d)
	for _, h := range authHeaders {
		delete(d.Headers, h) // verified; the signature or token is not kept
	}
	if err != nil {
		return reject(auth.Status(err), authReason(err)), store.Delivery{}, 0
	}
	if d.Source == event.SourceAlertmanager {
		return rc.receiveAlerts(ctx, d)
	}
	sd, a, ok := describe(d)
	if !ok {
		return a, sd, 0
	}
	return rc.accept(ctx, sd)
}

// accept stores a described delivery: 202 once stored, 200 for a
// delivery stored before, 503 when the store refuses it.
func (rc *Receiver) accept(ctx context.Context, sd store.Delivery) (answer, store.Delivery, int64) {
	id, dup, err := rc.Inbox.Accept(ctx, sd)
	switch {
	case err != nil:
		rc.Log.Warn("store refused delivery", logging.KeyDelivery, sd.DeliveryKey, "error", err)
		return answer{http.StatusServiceUnavailable, ResultUnavailable, ReasonStore, "store unavailable"}, sd, 0
	case dup:
		return answer{http.StatusOK, ResultDuplicate, "", "duplicate"}, sd, 0
	default:
		return answer{http.StatusAccepted, ResultAccepted, "", "accepted"}, sd, id
	}
}

// describe parses a verified delivery into the row to store; false with
// the answer when it is malformed or an event nobody routes.
func describe(d event.Delivery) (store.Delivery, answer, bool) {
	sd := store.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body}
	if d.Source != event.SourceGitHub {
		sd.DeliveryKey = event.BodyDeliveryKey(d.Source, d.Body)
		return sd, answer{}, true
	}
	ev, err := event.Parse(d)
	switch {
	case errors.Is(err, event.ErrUnsupported):
		return sd, answer{http.StatusAccepted, ResultIgnored, ReasonUnsupported, "ignored"}, false
	case err != nil:
		return sd, reject(http.StatusBadRequest, ReasonMalformed), false
	}
	sd.DeliveryKey, sd.RequestKey, sd.Kind, sd.Scope = ev.DeliveryKey, ev.RequestKey, ev.Kind, ev.Scope()
	if d.Source == event.SourceGitHub {
		// GitHub signs the body, not the delivery id: a captured body
		// resent under a fresh id is still the same delivery.
		sum := sha256.Sum256(d.Body)
		sd.BodyDigest = sum[:]
	}
	return sd, answer{}, true
}

func authReason(err error) string {
	switch {
	case errors.Is(err, auth.ErrUnsigned):
		return "signature-missing"
	case errors.Is(err, auth.ErrBadSignature):
		return "signature-invalid"
	case errors.Is(err, auth.ErrTooLarge):
		return ReasonTooLarge
	default:
		return ReasonUnknown
	}
}
