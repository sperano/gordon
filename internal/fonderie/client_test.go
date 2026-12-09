package fonderie

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const testToken = "s3cret-token"

func staticToken() (string, error) { return testToken, nil }

// recorded is one request a fake fonderie received.
type recorded struct {
	method, path, auth, accept string
	actors                     []string
}

// fakeAnswer is a fonderie answering every request status and body,
// recording each request on its channel.
func fakeAnswer(t *testing.T, status int, body string) (*Client, chan recorded) {
	t.Helper()
	reqs := make(chan recorded, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs <- recorded{method: r.Method, path: r.URL.EscapedPath(), auth: r.Header.Get("Authorization"),
			accept: r.Header.Get("Accept"), actors: r.Header.Values(ActorHeader)}
		w.Header().Set("Content-Type", contentJSON)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(ts.Close)
	return &Client{BaseURL: ts.URL + "/", Token: staticToken, HTTP: ts.Client()}, reqs
}

func readSnapshotFile(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "snapshot.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestClientSnapshot(t *testing.T) {
	t.Parallel()
	c, reqs := fakeAnswer(t, http.StatusOK, string(readSnapshotFile(t)))
	snap, err := c.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 11, 28, 12, 5, 0, 0, time.UTC); !snap.GeneratedAt.Equal(want) || len(snap.Queues) != 2 {
		t.Errorf("snapshot at %s with %d queues, want %s with 2", snap.GeneratedAt, len(snap.Queues), want)
	}
	got := <-reqs
	want := recorded{method: http.MethodGet, path: queuesPath, auth: "Bearer " + testToken, accept: contentJSON}
	if got.method != want.method || got.path != want.path || got.auth != want.auth || got.accept != want.accept ||
		got.actors != nil {
		t.Errorf("request %+v, want %+v", got, want)
	}
}

func TestClientSnapshotFailuresAreUnavailable(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		status     int
		want       string
	}{
		{"refused token", `{"error":"unauthorized"}`, http.StatusUnauthorized, "fonderie unavailable: fonderie: 401 unauthorized"},
		{"server error", `oops`, http.StatusInternalServerError, "fonderie unavailable: fonderie: 500 Internal Server Error"},
		{"undecodable", `{"queues":null}`, http.StatusOK, "fonderie unavailable: fonderie snapshot: snapshot without queues"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, _ := fakeAnswer(t, tc.status, tc.body)
			_, err := c.Snapshot(t.Context())
			if !errors.Is(err, ErrUnavailable) || err.Error() != tc.want {
				t.Errorf("err = %v, want %q wrapping ErrUnavailable", err, tc.want)
			}
		})
	}
}

func TestClientTokenErrorSendsNothing(t *testing.T) {
	t.Parallel()
	c, reqs := fakeAnswer(t, http.StatusOK, `{"queues":[]}`)
	c.Token = TokenFile(filepath.Join(t.TempDir(), "missing"))
	_, err := c.Snapshot(t.Context())
	if !errors.Is(err, ErrUnavailable) || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want ErrUnavailable wrapping the missing file", err)
	}
	if len(reqs) != 0 {
		t.Errorf("sent %+v without a token", <-reqs)
	}
}

func TestClientUnreachable(t *testing.T) {
	t.Parallel()
	c, _ := fakeAnswer(t, http.StatusOK, `{"queues":[]}`)
	c.HTTP = &http.Client{Transport: failingTransport{}}
	if _, err := c.Snapshot(t.Context()); !errors.Is(err, ErrUnavailable) || !errors.Is(err, errDial) {
		t.Errorf("err = %v, want ErrUnavailable wrapping the dial error", err)
	}
}

// errDial is failingTransport's error.
var errDial = errors.New("dial refused")

// failingTransport answers nothing: fonderie unreachable.
type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, errDial }

func TestErrorWithoutMessage(t *testing.T) {
	t.Parallel()
	if got, want := newError(http.StatusBadGateway, []byte("<html>")).Error(), "fonderie: 502 Bad Gateway"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

func TestTokenFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("  first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	token := TokenFile(path)
	if got, err := token(); got != "first" || err != nil {
		t.Fatalf("token() = %q, %v; want first", got, err)
	}
	// A rotated Secret: the next call reads the new token, no restart.
	if err := os.WriteFile(path, []byte("second"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := token(); got != "second" || err != nil {
		t.Fatalf("after rotation token() = %q, %v; want second", got, err)
	}
	if err := os.WriteFile(path, []byte(" \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := token(); !errors.Is(err, errEmptyToken) {
		t.Errorf("empty file: err = %v, want errEmptyToken", err)
	}
}
