package inject

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
)

var testKey = []byte(strings.Repeat("k", mcp.MinKeyBytes))

// fakeSource answers msgs (or err) and records what it was asked.
type fakeSource struct {
	msgs   []store.InjectedMessage
	err    error
	asked  []string
	ctxDue bool
}

func (f *fakeSource) Messages(ctx context.Context, tk int64, name string, in, aft int64) ([]store.InjectedMessage, error) {
	_, f.ctxDue = ctx.Deadline()
	f.asked = append(f.asked, strings.Join([]string{itoa(tk), name, itoa(in), itoa(aft)}, " "))
	return f.msgs, f.err
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

type fixture struct {
	keys     *mcp.Keyring
	src      *fakeSource
	h        *Handler
	mux      *http.ServeMux
	observed []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	keys, err := mcp.NewKeyring(testKey)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{keys: keys, src: &fakeSource{}, mux: http.NewServeMux()}
	f.h = New(keys, f.src, func(r string) { f.observed = append(f.observed, r) }, slog.New(slog.DiscardHandler))
	f.h.Register(f.mux)
	return f
}

// do sends method to path with the token of tokenTask (0: none).
func (f *fixture) do(method, path string, tokenTask int64, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if tokenTask != 0 {
		r.Header.Set("Authorization", "Bearer "+f.keys.Mint(tokenTask))
	}
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	return w
}

func (f *fixture) want(t *testing.T, w *httptest.ResponseRecorder, code int, body, result string) {
	t.Helper()
	if w.Code != code || w.Body.String() != body {
		t.Fatalf("answer %d %q, want %d %q", w.Code, w.Body.String(), code, body)
	}
	if result != "" && (len(f.observed) != 1 || f.observed[0] != result) {
		t.Fatalf("observed %v, want [%s]", f.observed, result)
	}
}

const route = "/v2/runs/vik-7-gordon-impl-opus/40/messages"

func TestMessagesAnswersTheDeliveries(t *testing.T) {
	f := newFixture(t)
	at := time.Date(2026, 12, 9, 1, 2, 3, 0, time.FixedZone("x", 3600))
	f.src.msgs = []store.InjectedMessage{
		{ID: 4, QueuedRun: "vik-7-gordon-followup-c9", Source: store.SourceImported, Ref: "https://v/tasks/7#comment-9",
			Body: "<p>also</p>", DeliveredAt: at},
		{ID: 6, QueuedRun: "vik-7-gordon-followup-msg12", Source: store.SourceGordon, Body: "and *this*", DeliveredAt: at},
	}
	w := f.do(http.MethodPost, route+"?after=3", task)
	f.want(t, w, http.StatusOK, `{"messages":[`+
		`{"id":4,"run":"vik-7-gordon-followup-c9","source":"vikunja","ref":"https://v/tasks/7#comment-9",`+
		`"body":"\u003cp\u003ealso\u003c/p\u003e","delivered_at":"2026-12-09T00:02:03Z"},`+
		`{"id":6,"run":"vik-7-gordon-followup-msg12","source":"gordon","ref":"","body":"and *this*",`+
		`"delivered_at":"2026-12-09T00:02:03Z"}]}`+"\n", ResultOK)
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type %q", got)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control %q", got)
	}
	if got := strings.Join(f.src.asked, ","); got != "7 vik-7-gordon-impl-opus 40 3" {
		t.Fatalf("asked %q", got)
	}
	if !f.src.ctxDue {
		t.Fatal("the source was asked without a deadline")
	}
}

// TestMessagesFrameAnAsksRelay: a do an ask sent for the owner is
// answered as the ask's relay, never as text the owner typed; the
// owner's own is answered as it is.
func TestMessagesFrameAnAsksRelay(t *testing.T) {
	f := newFixture(t)
	at := time.Date(2026, 12, 9, 0, 2, 3, 0, time.UTC)
	f.src.msgs = []store.InjectedMessage{
		{ID: 6, QueuedRun: "grdn-7-gordon-followup-msg12", Source: store.SourceGordon,
			Ref: "ask-for-owner/message/12", Body: "go ahead", DeliveredAt: at},
		{ID: 7, QueuedRun: "grdn-7-gordon-followup-msg13", Source: store.SourceGordon, Ref: "message/13",
			Body: "and this", DeliveredAt: at},
	}
	w := f.do(http.MethodPost, route, task)
	var got answer
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("answer %d %q: %v", w.Code, w.Body.String(), err)
	}
	if len(got.Messages) != 2 || got.Messages[0].Body != transcript.Relayed("", "go ahead") ||
		got.Messages[0].Ref != "ask-for-owner/message/12" || got.Messages[1].Body != "and this" {
		t.Fatalf("messages %+v", got.Messages)
	}
}

func TestMessagesAnswersAnEmptyListAfterZeroByDefault(t *testing.T) {
	f := newFixture(t)
	f.want(t, f.do(http.MethodPost, route, task), http.StatusOK, `{"messages":[]}`+"\n", ResultOK)
	if got := strings.Join(f.src.asked, ","); got != "7 vik-7-gordon-impl-opus 40 0" {
		t.Fatalf("asked %q", got)
	}
}

func TestMessagesRefusals(t *testing.T) {
	long := strings.Repeat("a", 64)
	for _, c := range []struct {
		name, path string
		token      int64
		header     []string
		srcErr     error
		code       int
		body       string
		result     string
	}{
		{name: "browser origin", path: route, token: task, header: []string{"Origin", "https://evil"},
			code: http.StatusForbidden, body: errOrigin, result: ResultRefused},
		{name: "no token", path: route, code: http.StatusUnauthorized, body: errAuth, result: ResultRefused},
		{name: "bad token", path: route, header: []string{"Authorization", "Bearer gmcp1_7_nope"},
			code: http.StatusUnauthorized, body: errAuth, result: ResultRefused},
		{name: "not a Task name", path: "/v2/runs/Vik_7/40/messages", token: task, code: http.StatusBadRequest,
			body: errName, result: ResultInvalid},
		{name: "a name too long", path: "/v2/runs/" + long + "/40/messages", token: task,
			code: http.StatusBadRequest, body: errName, result: ResultInvalid},
		{name: "inbox zero", path: "/v2/runs/vik-7/0/messages", token: task, code: http.StatusBadRequest,
			body: errInbox, result: ResultInvalid},
		{name: "inbox not a number", path: "/v2/runs/vik-7/x/messages", token: task, code: http.StatusBadRequest,
			body: errInbox, result: ResultInvalid},
		{name: "after negative", path: route + "?after=-1", token: task, code: http.StatusBadRequest,
			body: errAfter, result: ResultInvalid},
		{name: "after not a number", path: route + "?after=x", token: task, code: http.StatusBadRequest,
			body: errAfter, result: ResultInvalid},
		{name: "not a live run", path: route, token: task, srcErr: store.ErrNotLiveRun,
			code: http.StatusNotFound, body: errNotLive, result: ResultNotFound},
		{name: "a failure", path: route, token: task, srcErr: errors.New("db down"),
			code: http.StatusInternalServerError, body: errInternal, result: ResultUnavailable},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.src.err = c.srcErr
			w := f.do(http.MethodPost, c.path, c.token, c.header...)
			f.want(t, w, c.code, c.body+"\n", c.result)
			if c.code == http.StatusUnauthorized && w.Header().Get("WWW-Authenticate") != `Bearer realm="gordon-messages"` {
				t.Fatalf("WWW-Authenticate %q", w.Header().Get("WWW-Authenticate"))
			}
			if c.srcErr == nil && len(f.src.asked) != 0 {
				t.Fatalf("a refused request asked the source: %v", f.src.asked)
			}
		})
	}
}

func TestMessagesTakesOnlyPost(t *testing.T) {
	f := newFixture(t)
	w := f.do(http.MethodGet, route, task)
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
		t.Fatalf("GET answered %d Allow %q, want 405 Allow POST", w.Code, w.Header().Get("Allow"))
	}
}

func TestMessagesBusy(t *testing.T) {
	f := newFixture(t)
	if !f.h.acquire(task) {
		t.Fatal("the first slot was refused")
	}
	f.want(t, f.do(http.MethodPost, route, task), http.StatusServiceUnavailable, errBusy+"\n", ResultUnavailable)
	f.observed = nil
	f.want(t, f.do(http.MethodPost, route, task+1), http.StatusOK, `{"messages":[]}`+"\n", ResultOK)
	f.h.release(task)
	for range maxRequests {
		f.h.slots <- struct{}{}
	}
	f.observed = nil
	f.want(t, f.do(http.MethodPost, route, task), http.StatusServiceUnavailable, errBusy+"\n", ResultUnavailable)
	for range maxRequests {
		<-f.h.slots
	}
	if len(f.h.inFlight) != 0 {
		t.Fatalf("in flight %v after every request ended", f.h.inFlight)
	}
}

// TestMessagesBearerSchemeIsCaseInsensitiveAndSingle: the token is read
// from exactly one Authorization header, its scheme in any case (RFC
// 6750); two headers are refused even when both carry the token.
func TestMessagesBearerSchemeIsCaseInsensitiveAndSingle(t *testing.T) {
	for name, tc := range map[string]struct {
		schemes []string
		code    int
		body    string
		result  string
	}{
		"lower case scheme": {[]string{"bearer "}, http.StatusOK, `{"messages":[]}` + "\n", ResultOK},
		"two headers":       {[]string{"Bearer ", "Bearer "}, http.StatusUnauthorized, errAuth + "\n", ResultRefused},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			r := httptest.NewRequest(http.MethodPost, route, nil)
			for _, s := range tc.schemes {
				r.Header.Add("Authorization", s+f.keys.Mint(task))
			}
			w := httptest.NewRecorder()
			f.mux.ServeHTTP(w, r)
			f.want(t, w, tc.code, tc.body, tc.result)
		})
	}
}
