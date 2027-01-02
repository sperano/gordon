package intake

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/auth"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/store"
)

var testKey = []byte("intake-test-key")

const (
	testSlots    = 4
	testDeadline = 5 * time.Second
	// testBytes is the harness's byte budget: the largest body cap, as
	// the configuration's minimum.
	testBytes = auth.MaxGitHubBodyBytes
	prBody    = `{"action":"opened","repository":{"full_name":"sperano/gordon"},` +
		`"pull_request":{"number":3,"head":{"sha":"abc"},"title":"secret-prompt ghp_abcdefghijklmnopqrstuvwxyz"}}`
	vikunjaBody = `{"event_name":"task.comment.created","data":{"task":{"id":5,"project_id":7},` +
		`"comment":{"id":9,"comment":"/gordon x"},"doer":{"username":"eric"}}}`
)

// memInbox stores deliveries like the real inbox: once per delivery key.
type memInbox struct {
	mu   sync.Mutex
	rows []store.Delivery
	err  error
}

func (m *memInbox) Accept(_ context.Context, d store.Delivery) (int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return 0, false, m.err
	}
	for _, r := range m.rows {
		if r.DeliveryKey == d.DeliveryKey || (d.BodyDigest != nil && bytes.Equal(r.BodyDigest, d.BodyDigest)) {
			return 0, true, nil
		}
	}
	m.rows = append(m.rows, d)
	return int64(len(m.rows)), false, nil
}

type harness struct {
	rc    *Receiver
	inbox *memInbox
	logs  *bytes.Buffer
}

func newHarness() harness {
	inbox, logs := &memInbox{}, &bytes.Buffer{}
	keys := auth.Keys{event.SourceTask: testKey, event.SourceGitHub: testKey,
		event.SourceImageBuild: testKey}
	rc := &Receiver{Inbox: inbox, Keys: func() auth.Keys { return keys }, Slots: NewSlots(testSlots, testBytes),
		Metrics: metrics.New(), Log: logging.New(logs, slog.LevelDebug), Deadline: testDeadline}
	return harness{rc, inbox, logs}
}

func (h harness) mux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle(Path, h.rc)
	return mux
}

func signed(t *testing.T, source event.Source, body string, headers map[string]string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhook/"+string(source), strings.NewReader(body))
	name, value, err := auth.Sign(source, testKey, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(name, value)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req
}

// signedPR is a verified GitHub pull_request delivery with the given id.
func signedPR(t *testing.T, guid string) *http.Request {
	t.Helper()
	return signed(t, event.SourceGitHub, prBody, map[string]string{
		event.GitHubEventHeader: "pull_request", event.GitHubDeliveryHeader: guid})
}

func (h harness) do(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.mux().ServeHTTP(rec, req)
	return rec
}

func (h harness) intake(source, result, reason string) float64 {
	return testutil.ToFloat64(h.rc.Metrics.Intake.WithLabelValues(source, result, reason))
}

func TestAcceptsAndStoresVerifiedDelivery(t *testing.T) {
	h := newHarness()
	rec := h.do(signedPR(t, "guid-1"))
	if rec.Code != http.StatusAccepted || strings.TrimSpace(rec.Body.String()) != "accepted" {
		t.Fatalf("answer %d %q, want 202 accepted", rec.Code, rec.Body.String())
	}
	if len(h.inbox.rows) != 1 {
		t.Fatalf("%d rows stored, want 1", len(h.inbox.rows))
	}
	got := h.inbox.rows[0]
	if got.DeliveryKey != "github/delivery/guid-1" || got.Scope != "github/sperano/gordon" ||
		string(got.Body) != prBody || len(got.Headers) != 2 {
		t.Fatalf("stored %+v, want the delivery key, scope, body and the two event headers", got)
	}
	if _, kept := got.Headers[auth.GitHubHeader]; kept {
		t.Fatalf("stored headers keep the signature: %+v", got.Headers)
	}
	if h.intake("github", ResultAccepted, "") != 1 {
		t.Fatal("accepted delivery not counted")
	}
	for _, leak := range []string{"secret-prompt", "ghp_"} {
		if strings.Contains(h.logs.String(), leak) {
			t.Fatalf("log line leaks %q: %s", leak, h.logs.String())
		}
	}
	if !strings.Contains(h.logs.String(), `"delivery_key":"github/delivery/guid-1"`) ||
		!strings.Contains(h.logs.String(), `"inbox_id":1`) {
		t.Fatalf("log line lacks the correlation keys: %s", h.logs.String())
	}
}

func TestVikunjaWebhookIsAnUnknownSource(t *testing.T) {
	for _, path := range []string{"/webhook/vikunja", "/v1/webhook/vikunja"} {
		h := newHarness()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(vikunjaBody))
		req.Header.Set("X-Gordon-Signature", strings.Repeat("0", 64))
		mux := http.NewServeMux()
		mux.Handle(Path, h.rc)
		mux.Handle(PathV1, h.rc)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound || strings.TrimSpace(rec.Body.String()) != ReasonUnknown {
			t.Fatalf("%s answered %d %q, want 404 %s", path, rec.Code, rec.Body.String(), ReasonUnknown)
		}
		if len(h.inbox.rows) != 0 {
			t.Fatalf("%s stored %d rows", path, len(h.inbox.rows))
		}
		// vikunja is no source any more: its label is other.
		if h.intake(metrics.Other, ResultRejected, ReasonUnknown) != 1 {
			t.Fatalf("%s not counted as rejected/%s", path, ReasonUnknown)
		}
	}
}

func TestWikiCommentWebhookIsAnUnknownSource(t *testing.T) {
	h := newHarness()
	body := `{"page":1}`
	req := httptest.NewRequest(http.MethodPost, "/webhook/wiki-comment", strings.NewReader(body))
	req.Header.Set(auth.DispatchHeader, "sha256="+auth.Digest(testKey, []byte(body)))
	rec := h.do(req)
	if rec.Code != http.StatusNotFound || strings.TrimSpace(rec.Body.String()) != ReasonUnknown || len(h.inbox.rows) != 0 {
		t.Fatalf("answered %d %q with %d rows, want 404 %s and none", rec.Code, rec.Body.String(), len(h.inbox.rows), ReasonUnknown)
	}
	if h.intake(metrics.Other, ResultRejected, ReasonUnknown) != 1 {
		t.Fatalf("not counted as rejected/%s", ReasonUnknown)
	}
}

func TestRedeliveryIsDuplicateWithoutSecondRow(t *testing.T) {
	h := newHarness()
	h.do(signedPR(t, "guid-1"))
	rec := h.do(signedPR(t, "guid-1"))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "duplicate" || len(h.inbox.rows) != 1 {
		t.Fatalf("redelivery answered %d %q with %d rows, want 200 duplicate and 1 row", rec.Code, rec.Body.String(), len(h.inbox.rows))
	}
}

func TestGitHubKeepsParsingHeaders(t *testing.T) {
	h := newHarness()
	body := `{"action":"opened","repository":{"full_name":"sperano/gordon"},"pull_request":{"number":3,"head":{"sha":"abc"}}}`
	rec := h.do(signed(t, event.SourceGitHub, body, map[string]string{
		event.GitHubEventHeader: "pull_request", event.GitHubDeliveryHeader: "guid-1", "X-Other": "dropped"}))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("answer %d %q", rec.Code, rec.Body.String())
	}
	got := h.inbox.rows[0]
	if got.DeliveryKey != "github/delivery/guid-1" || got.Scope != "github/sperano/gordon" ||
		len(got.Headers) != 2 || got.Headers[event.GitHubEventHeader] != "pull_request" ||
		got.Headers[event.GitHubDeliveryHeader] != "guid-1" {
		t.Fatalf("stored %+v", got)
	}
}

func TestGitHubBodyResentUnderNewDeliveryIsDuplicate(t *testing.T) {
	h := newHarness()
	body := `{"action":"opened","repository":{"full_name":"sperano/gordon"},"pull_request":{"number":3,"head":{"sha":"abc"}}}`
	send := func(guid string) *httptest.ResponseRecorder {
		return h.do(signed(t, event.SourceGitHub, body, map[string]string{
			event.GitHubEventHeader: "pull_request", event.GitHubDeliveryHeader: guid}))
	}
	if rec := send("guid-1"); rec.Code != http.StatusAccepted {
		t.Fatalf("first delivery %d", rec.Code)
	}
	rec := send("guid-2")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "duplicate" || len(h.inbox.rows) != 1 {
		t.Fatalf("replay under a new id answered %d %q with %d rows, want 200 duplicate and 1 row",
			rec.Code, rec.Body.String(), len(h.inbox.rows))
	}
	sum := sha256.Sum256([]byte(body))
	if !bytes.Equal(h.inbox.rows[0].BodyDigest, sum[:]) {
		t.Fatalf("body digest %x, want the body's SHA-256", h.inbox.rows[0].BodyDigest)
	}
}

func TestDispatchSourcesKeyedByBodyDigest(t *testing.T) {
	h := newHarness()
	h.do(signed(t, event.SourceImageBuild, `{"page":1}`, nil))
	h.do(signed(t, event.SourceImageBuild, `{"page":2}`, nil))
	rec := h.do(signed(t, event.SourceImageBuild, `{"page":1}`, nil))
	if rec.Code != http.StatusOK || len(h.inbox.rows) != 2 {
		t.Fatalf("third delivery %d with %d rows, want the repeat a duplicate of 2 rows", rec.Code, len(h.inbox.rows))
	}
	sum := sha256.Sum256([]byte(`{"page":1}`))
	if k, want := h.inbox.rows[0].DeliveryKey, "image-build/body/"+hex.EncodeToString(sum[:16]); k != want {
		t.Fatalf("delivery key %q, want %q", k, want)
	}
}

func TestRefusals(t *testing.T) {
	cases := []struct {
		name   string
		req    func(t *testing.T) *http.Request
		status int
		result string
		reason string
	}{
		{"unknown source", func(t *testing.T) *http.Request {
			return httptest.NewRequest(http.MethodPost, "/webhook/gitlab", strings.NewReader("{}"))
		}, http.StatusNotFound, ResultRejected, ReasonUnknown},
		{"wrong method", func(t *testing.T) *http.Request {
			return httptest.NewRequest(http.MethodGet, "/webhook/github", nil)
		}, http.StatusMethodNotAllowed, ResultRejected, ReasonMethod},
		{"no length", func(t *testing.T) *http.Request {
			r := signedPR(t, "guid-1")
			r.ContentLength = -1
			return r
		}, http.StatusLengthRequired, ResultRejected, ReasonLength},
		{"over cap", func(t *testing.T) *http.Request {
			r := signedPR(t, "guid-1")
			r.ContentLength = auth.MaxGitHubBodyBytes + 1
			r.Body = io.NopCloser(failingReader{t})
			return r
		}, http.StatusRequestEntityTooLarge, ResultRejected, ReasonTooLarge},
		{"cut short", func(t *testing.T) *http.Request {
			r := signedPR(t, "guid-1")
			r.ContentLength = int64(len(prBody) + 10)
			return r
		}, http.StatusBadRequest, ResultRejected, ReasonIncomplete},
		{"unsigned", func(t *testing.T) *http.Request {
			return httptest.NewRequest(http.MethodPost, "/webhook/github", strings.NewReader(prBody))
		}, http.StatusUnauthorized, ResultRejected, "signature-missing"},
		{"bad signature", func(t *testing.T) *http.Request {
			r := signedPR(t, "guid-1")
			r.Header.Set(auth.GitHubHeader, "sha256="+strings.Repeat("0", 64))
			return r
		}, http.StatusForbidden, ResultRejected, "signature-invalid"},
		{"signed for another body", func(t *testing.T) *http.Request {
			r := signed(t, event.SourceGitHub, `{}`, map[string]string{
				event.GitHubEventHeader: "pull_request", event.GitHubDeliveryHeader: "guid-1"})
			r.Body, r.ContentLength = io.NopCloser(strings.NewReader(prBody)), int64(len(prBody))
			return r
		}, http.StatusForbidden, ResultRejected, "signature-invalid"},
		{"github without delivery id", func(t *testing.T) *http.Request {
			return signed(t, event.SourceGitHub, `{}`, map[string]string{event.GitHubEventHeader: "push"})
		}, http.StatusBadRequest, ResultRejected, ReasonMalformed},
		{"unsupported event", func(t *testing.T) *http.Request {
			return signed(t, event.SourceGitHub, `{}`, map[string]string{
				event.GitHubEventHeader: "star", event.GitHubDeliveryHeader: "guid-1"})
		}, http.StatusAccepted, ResultIgnored, ReasonUnsupported},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness()
			rec := h.do(tc.req(t))
			if rec.Code != tc.status {
				t.Fatalf("status %d (%q), want %d", rec.Code, rec.Body.String(), tc.status)
			}
			if len(h.inbox.rows) != 0 {
				t.Fatalf("%d rows stored for a refused delivery", len(h.inbox.rows))
			}
			src := strings.TrimPrefix(tc.req(t).URL.Path, "/webhook/")
			if h.intake(metrics.Bound(src, metrics.Sources), tc.result, tc.reason) != 1 {
				t.Fatalf("not counted as %s/%s", tc.result, tc.reason)
			}
		})
	}
}

// failingReader fails the test when the receiver reads a body it should
// have refused from its declared length alone.
type failingReader struct{ t *testing.T }

func (f failingReader) Read([]byte) (int, error) {
	f.t.Error("body read despite its declared length over the cap")
	return 0, io.EOF
}

func TestStoreFailureIsNotAcknowledged(t *testing.T) {
	h := newHarness()
	h.inbox.err = errors.New("connection refused")
	rec := h.do(signedPR(t, "guid-1"))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("answer %d with the store down, want 503 so the sender retries", rec.Code)
	}
	if h.intake("github", ResultUnavailable, ReasonStore) != 1 {
		t.Fatal("store failure not counted")
	}
	h.inbox.err = nil
	if rec := h.do(signedPR(t, "guid-1")); rec.Code != http.StatusAccepted {
		t.Fatalf("retry after the outage answered %d, want 202", rec.Code)
	}
}

func TestBusyWhenPeerShareIsHeld(t *testing.T) {
	h := newHarness()
	h.rc.Deadline = 50 * time.Millisecond
	req := signedPR(t, "guid-1")
	p := h.rc.Proxies.Client(req)
	held := max(1, testSlots/PeerShares)
	for range held {
		if !h.rc.Slots.Acquire(context.Background(), p, 0) {
			t.Fatal("could not take the peer's share")
		}
	}
	if rec := h.do(req); rec.Code != http.StatusServiceUnavailable || len(h.inbox.rows) != 0 {
		t.Fatalf("answer %d with the peer's share held, want 503 and nothing stored", rec.Code)
	}
	if h.intake("github", ResultUnavailable, ReasonBusy) != 1 {
		t.Fatal("busy refusal not counted")
	}
}

func TestPeerShareIsPerClientBehindTrustedProxy(t *testing.T) {
	h := newHarness()
	h.rc.Deadline = 50 * time.Millisecond
	proxies, err := ParseProxies("10.42.0.0/16")
	if err != nil {
		t.Fatal(err)
	}
	h.rc.Proxies = proxies
	via := func(client string) *http.Request {
		req := signedPR(t, "guid-1")
		req.RemoteAddr = "10.42.0.9:40000" // the ingress proxy
		req.Header.Set(ForwardedForHeader, client)
		return req
	}
	for range max(1, testSlots/PeerShares) {
		if !h.rc.Slots.Acquire(context.Background(), "203.0.113.1", 0) {
			t.Fatal("could not take the slow client's share")
		}
	}
	if rec := h.do(via("203.0.113.1")); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("slow client's next request answered %d, want 503 busy", rec.Code)
	}
	if rec := h.do(via("198.51.100.2")); rec.Code != http.StatusAccepted || len(h.inbox.rows) != 1 {
		t.Fatalf("another client through the same proxy answered %d, want 202 accepted", rec.Code)
	}
}

func TestBusyWhenByteBudgetIsHeld(t *testing.T) {
	h := newHarness()
	h.rc.Deadline = 50 * time.Millisecond
	req := signedPR(t, "guid-1")
	other := "198.51.100.9"
	held := int64(testBytes - len(prBody) + 1) // one byte short of room for the delivery
	if !h.rc.Slots.Acquire(context.Background(), other, held) {
		t.Fatal("could not take the budget")
	}
	req.Body = io.NopCloser(failingReader{t})
	if rec := h.do(req); rec.Code != http.StatusServiceUnavailable || len(h.inbox.rows) != 0 {
		t.Fatalf("answer %d with the byte budget held, want 503 and nothing stored", rec.Code)
	}
	if h.intake("github", ResultUnavailable, ReasonBusy) != 1 {
		t.Fatal("byte budget refusal not counted as busy")
	}
	h.rc.Slots.Release(other, held)
	if rec := h.do(signedPR(t, "guid-1")); rec.Code != http.StatusAccepted {
		t.Fatalf("answer %d once the budget was released, want 202", rec.Code)
	}
	if h.rc.Slots.inBytes != 0 || h.rc.Slots.inUse != 0 {
		t.Fatalf("delivery left %d bytes, %d slots held", h.rc.Slots.inBytes, h.rc.Slots.inUse)
	}
}

func TestIPv6ClientsShareTheirSlash64(t *testing.T) {
	h := newHarness()
	h.rc.Deadline = 50 * time.Millisecond
	at := func(remote string) *http.Request {
		req := signedPR(t, "guid-1")
		req.RemoteAddr = remote
		return req
	}
	for range max(1, testSlots/PeerShares) {
		if !h.rc.Slots.Acquire(context.Background(), "2001:db8:0:7::/64", 0) {
			t.Fatal("could not take the /64's share")
		}
	}
	if rec := h.do(at("[2001:db8:0:7::2]:40000")); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("another address of the same /64 answered %d, want 503 busy", rec.Code)
	}
	if rec := h.do(at("[2001:db8:0:8::1]:40000")); rec.Code != http.StatusAccepted || len(h.inbox.rows) != 1 {
		t.Fatalf("another /64 answered %d, want 202 accepted", rec.Code)
	}
}

// trickle yields its bytes a few at a time, then the end.
type trickle struct {
	data []byte
	step int
}

func (r *trickle) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data[:min(r.step, len(r.data))])
	r.data = r.data[n:]
	return n, nil
}

func TestReadExactlyGrowsAsBytesArrive(t *testing.T) {
	body, err := readExactly(&trickle{data: []byte("short"), step: 2}, auth.MaxGitHubBodyBytes)
	if !errors.Is(err, io.ErrUnexpectedEOF) || string(body) != "short" {
		t.Fatalf("readExactly = %q, %v; want the bytes sent and io.ErrUnexpectedEOF", body, err)
	}
	if cap(body) > initialBodyBuffer {
		t.Fatalf("buffer of %d bytes for 5 received, want at most %d whatever the declared length",
			cap(body), initialBodyBuffer)
	}
}

func TestReadExactlyReadsTheDeclaredLength(t *testing.T) {
	const declared = 3*initialBodyBuffer + 7
	data := bytes.Repeat([]byte("x"), declared+10)
	src := &trickle{data: data, step: 1000}
	body, err := readExactly(src, declared)
	if err != nil || !bytes.Equal(body, data[:declared]) {
		t.Fatalf("readExactly = %d bytes, %v; want the first %d", len(body), err, declared)
	}
	if len(src.data) != 10 {
		t.Fatalf("%d bytes left unread, want the 10 past the declared length", len(src.data))
	}
	if cap(body) != declared {
		t.Fatalf("buffer of %d bytes kept for a body of %d, want exactly the declared length", cap(body), declared)
	}
}

func TestReadExactlyEmptyBody(t *testing.T) {
	body, err := readExactly(failingReader{t}, 0)
	if err != nil || len(body) != 0 {
		t.Fatalf("readExactly = %q, %v; want nothing, nil", body, err)
	}
}

func TestReadExactlyPassesReadErrors(t *testing.T) {
	want := errors.New("connection reset")
	_, err := readExactly(io.MultiReader(strings.NewReader("ab"), iotest.ErrReader(want)), 10)
	if !errors.Is(err, want) {
		t.Fatalf("readExactly = %v, want %v", err, want)
	}
}
