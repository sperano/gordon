package runstream

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const runPath = "/api/v1/runs/hollingsworth/kelos-agents/" + testUID

// lucarneServer answers runPath with snapshot and runPath/events with
// events, recording each request.
func lucarneServer(t *testing.T, snapshot, events http.HandlerFunc) (*Client, *[]*http.Request) {
	t.Helper()
	var seen []*http.Request
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+runPath, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r)
		snapshot(w, r)
	})
	mux.HandleFunc("GET "+runPath+"/events", func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r)
		events(w, r)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, Cluster: "hollingsworth", Namespace: "kelos-agents", HTTP: srv.Client()}, &seen
}

func answer(status int, contentType, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		io.WriteString(w, body) //nolint:errcheck // test server
	}
}

func TestClientSnapshot(t *testing.T) {
	body := `{"schema":"lucarne.transcript/v1","run":{"phase":"running"},"attempts":[{"id":"a"}],
		"events":[{"id":"e1"}],"stream":{"epoch":"ep","lastSeq":9,"droppedEvents":2},"limits":{}}`
	c, seen := lucarneServer(t, answer(http.StatusOK, "application/json", body), nil)
	s, err := c.Snapshot(ctx(t), testUID)
	if err != nil {
		t.Fatal(err)
	}
	if string(s.Run) != `{"phase":"running"}` || len(s.Attempts) != 1 || string(s.Events[0]) != `{"id":"e1"}` ||
		s.Stream.Epoch != "ep" || s.Stream.LastSeq != 9 || s.Stream.DroppedEvents != 2 {
		t.Fatalf("Snapshot = %+v", s)
	}
	if got := (*seen)[0].Header.Get("Accept"); got != "application/json" {
		t.Fatalf("Accept = %q", got)
	}
}

func TestClientSnapshotErrors(t *testing.T) {
	for name, c := range map[string]struct {
		h       http.HandlerFunc
		err     error
		message string
	}{
		"run not found": {h: answer(http.StatusNotFound, "application/json",
			`{"error":{"code":"run_not_found","message":"no"}}`), err: ErrRunNotFound},
		"other 404": {h: answer(http.StatusNotFound, "text/plain", "nope"), message: `lucarne: status 404 ""`},
		"unavailable": {h: answer(http.StatusServiceUnavailable, "application/json",
			`{"error":{"code":"unavailable","message":"busy"}}`), message: `lucarne: status 503 "unavailable"`},
		"no epoch": {h: answer(http.StatusOK, "application/json", `{"run":{},"stream":{}}`),
			message: "lucarne snapshot: no epoch or run"},
		"no run": {h: answer(http.StatusOK, "application/json", `{"stream":{"epoch":"ep"}}`),
			message: "lucarne snapshot: no epoch or run"},
		"null run": {h: answer(http.StatusOK, "application/json", `{"run":null,"stream":{"epoch":"ep"}}`),
			message: "lucarne snapshot: no epoch or run"},
		"too large": {h: answer(http.StatusOK, "application/json", `{"run":"`+strings.Repeat("x", maxSnapshotBytes)+`"}`),
			message: fmt.Sprintf("lucarne snapshot: larger than %d bytes", maxSnapshotBytes)},
		"not json": {h: answer(http.StatusOK, "application/json", `{`),
			message: "lucarne snapshot: unexpected end of JSON input"},
	} {
		t.Run(name, func(t *testing.T) {
			cl, _ := lucarneServer(t, c.h, nil)
			_, err := cl.Snapshot(ctx(t), testUID)
			if c.err != nil && !errors.Is(err, c.err) || c.message != "" && (err == nil || err.Error() != c.message) {
				t.Fatalf("Snapshot = %v, want %v%s", err, c.err, c.message)
			}
		})
	}
}

func TestClientEvents(t *testing.T) {
	c, seen := lucarneServer(t, nil, answer(http.StatusOK, "text/event-stream; charset=utf-8", "event: live\n\n"))
	body, err := c.Events(ctx(t), testUID, "ep", 9)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	if b, _ := io.ReadAll(body); string(b) != "event: live\n\n" {
		t.Fatalf("body = %q", b)
	}
	r := (*seen)[0]
	if r.URL.Query().Get("after") != "ep:9" || r.Header.Get("Last-Event-ID") != "ep:9" ||
		r.Header.Get("Accept") != "text/event-stream" {
		t.Fatalf("request %s with %v", r.URL, r.Header)
	}
}

func TestClientEventsErrors(t *testing.T) {
	for name, c := range map[string]struct {
		h       http.HandlerFunc
		err     error
		message string
	}{
		"closed": {h: answer(http.StatusNoContent, "", ""), err: ErrStreamClosed},
		"run not found": {h: answer(http.StatusNotFound, "application/json", `{"error":{"code":"run_not_found"}}`),
			err: ErrRunNotFound},
		"not a stream": {h: answer(http.StatusOK, "application/json", `{}`),
			message: `lucarne events: content type "application/json"`},
		"bad request": {h: answer(http.StatusBadRequest, "application/json", `{"error":{"code":"invalid_run_key"}}`),
			message: `lucarne: status 400 "invalid_run_key"`},
	} {
		t.Run(name, func(t *testing.T) {
			cl, _ := lucarneServer(t, nil, c.h)
			_, err := cl.Events(ctx(t), testUID, "ep", 1)
			if c.err != nil && !errors.Is(err, c.err) || c.message != "" && (err == nil || err.Error() != c.message) {
				t.Fatalf("Events = %v, want %v%s", err, c.err, c.message)
			}
		})
	}
}
