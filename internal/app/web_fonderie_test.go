package app

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"testing/fstest"

	"github.com/sperano/gordon/internal/graph/graphtest"
)

// tokenFonderie answers the queues, the event stream (one snapshot,
// then open until the client goes) and a cancel of any build (404), to
// a request bearing the content of its token file; 401 otherwise.
func tokenFonderie(t *testing.T, tokenFile string) *httptest.Server {
	t.Helper()
	const snap = `{"generatedAt":"2026-12-09T09:00:00Z","queues":[]}`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, err := os.ReadFile(tokenFile)
		if err != nil || r.Header.Get("Authorization") != "Bearer "+string(token) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/queues":
			_, _ = w.Write([]byte(snap))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/events":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: snapshot\ndata: " + snap + "\n\n"))
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"build not found"}`))
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestWebRelaysFonderieWithItsRotatedToken(t *testing.T) {
	dir := t.TempDir()
	tokenFile := writeFile(t, dir, "fonderie-token", "first")
	ts := tokenFonderie(t, tokenFile)
	cfg := webConfig()
	cfg.Owner, cfg.FonderieURL, cfg.FonderieTokenFile = "eric", ts.URL, tokenFile
	addrs, _ := runWebConfig(t, cfg, fstest.MapFS{"index.html": {Data: []byte(webIndex)}}, &graphtest.Store{},
		slog.New(slog.DiscardHandler), 2)
	status, body := post(t, addrs[ServerWeb], "eric", "{ builds { status snapshot { generatedAt } } }")
	if want := `{"data":{"builds":{"status":"UP","snapshot":{"generatedAt":"2026-12-09T09:00:00Z"}}}}`; status != http.StatusOK ||
		body != want {
		t.Fatalf("builds = %d %q, want %s", status, body, want)
	}
	// The Secret rotates: fonderie takes the new token, and so does the
	// next call, without a restart.
	writeFile(t, dir, "fonderie-token", "second")
	cancel := `mutation { cancelBuild(id: \"b-1\") { outcome message } }`
	status, body = post(t, addrs[ServerWeb], "eric", cancel)
	if want := `{"data":{"cancelBuild":{"outcome":"NOT_FOUND","message":"build not found"}}}`; status != http.StatusOK ||
		body != want {
		t.Fatalf("cancelBuild = %d %q, want %s", status, body, want)
	}
}

func TestWebBuildsOffWithoutFonderie(t *testing.T) {
	addrs, _ := runWebAPI(t, fstest.MapFS{"index.html": {Data: []byte(webIndex)}}, &graphtest.Store{},
		slog.New(slog.DiscardHandler))
	status, body := post(t, addrs[ServerWeb], "eric", "{ builds { status } }")
	if want := `{"data":{"builds":{"status":"OFF"}}}`; status != http.StatusOK || body != want {
		t.Fatalf("builds = %d %q, want %s", status, body, want)
	}
}

func TestBuildsRelayNeedsTheAPI(t *testing.T) {
	cfg := webConfig()
	cfg.FonderieURL, cfg.FonderieTokenFile = "http://fonderie", "/token"
	if r := buildsRelay(cfg, nil, slog.New(slog.DiscardHandler)); r != nil {
		t.Fatal("a relay without the API")
	}
	if f := fonderieOf(nil); f != nil {
		t.Fatalf("fonderieOf(nil) = %#v, want a nil interface", f)
	}
}
