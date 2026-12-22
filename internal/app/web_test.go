package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/intake"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/usage"
	"github.com/sperano/gordon/internal/web"
	"github.com/sperano/gordon/internal/webapi"
)

const webIndex = "<!doctype html><title>gordon</title>"

func webConfig() config.Web {
	return config.Web{ListenAddr: "127.0.0.1:0", AdminAddr: "127.0.0.1:0", ShutdownGrace: testGrace}
}

// runWeb starts serveWeb and returns its listeners' addresses and a stop
// function returning serveWeb's error. The server also stops when the test
// ends, so a test that fails before calling stop leaks nothing.
func runWeb(t *testing.T, files fstest.MapFS, log *slog.Logger) (map[string]string, func() error) {
	t.Helper()
	return runWebAPI(t, files, nil, log)
}

// runWebAPI is runWeb with the API reading s (off when nil).
func runWebAPI(t *testing.T, files fstest.MapFS, s webapi.Store, log *slog.Logger) (map[string]string, func() error) {
	t.Helper()
	cfg := webConfig()
	cfg.Owner = "eric"
	return runWebConfig(t, cfg, files, s, log, 2)
}

// runWebConfig is runWebAPI with cfg, waiting for its listeners
// listeners.
func runWebConfig(t *testing.T, cfg config.Web, files fstest.MapFS, s webapi.Store, log *slog.Logger,
	listeners int) (map[string]string, func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	a := newAddrs(listeners)
	done := make(chan error, 1)
	go func() { done <- serveWeb(ctx, cfg, files, s, nil, log, a.on) }()
	stop := sync.OnceValue(func() error {
		cancel()
		return <-done
	})
	t.Cleanup(func() { _ = stop() })
	return a.wait(t, listeners), stop
}

func fetch(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(body))
}

func TestWebServesTheAppAndItsProbes(t *testing.T) {
	addrs, stop := runWeb(t, fstest.MapFS{"index.html": {Data: []byte(webIndex)}}, slog.New(slog.DiscardHandler))
	for _, path := range []string{"/", "/tasks/12"} {
		if status, body := fetch(t, "http://"+addrs[ServerWeb]+path); status != http.StatusOK || body != webIndex {
			t.Errorf("GET %s = %d %q, want the entry page", path, status, body)
		}
	}
	if status, body := fetch(t, "http://"+addrs[ServerWeb]+PathReadyz); status != http.StatusOK || body != webIndex {
		t.Errorf("public %s = %d %q, want the entry page (probes are on the admin listener)", PathReadyz, status, body)
	}
	if status, body := fetch(t, "http://"+addrs[ServerAdmin]+PathReadyz); status != http.StatusOK || body != "ready" {
		t.Errorf("readyz = %d %q, want 200 ready", status, body)
	}
	// The three entry pages above are the public listener's timed requests.
	const timed = `gordon_web_request_duration_seconds_count{method="GET",route="app",status="2xx"} 3`
	if status, body := fetch(t, "http://"+addrs[ServerAdmin]+PathMetrics); status != http.StatusOK ||
		!strings.Contains(body, timed+"\n") {
		t.Errorf("metrics = %d, want 200 with %s", status, timed)
	}
	if err := stop(); err != nil {
		t.Fatalf("serveWeb returned %v after its context ended, want nil", err)
	}
}

// post sends a GraphQL query as user to the web listener at addr.
func post(t *testing.T, addr, user, query string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+webapi.PathGraphQL,
		strings.NewReader(`{"query":"`+query+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(webapi.OwnerHeader, user)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(body))
}

func TestWebServesTheAPIBesideTheApp(t *testing.T) {
	s := &graphtest.Store{}
	addrs, _ := runWebAPI(t, fstest.MapFS{"index.html": {Data: []byte(webIndex)}}, s, slog.New(slog.DiscardHandler))
	if status, body := post(t, addrs[ServerWeb], "eric", "{ projects }"); status != http.StatusOK ||
		body != `{"data":{"projects":[]}}` {
		t.Errorf("owner's query = %d %q, want 200 with the projects", status, body)
	}
	if status, body := post(t, addrs[ServerWeb], "mallory", "{ projects }"); status != http.StatusForbidden ||
		body != `{"error":"not the owner"}` {
		t.Errorf("another user's query = %d %q, want 403", status, body)
	}
	if status, body := fetch(t, "http://"+addrs[ServerWeb]+"/tasks/12"); status != http.StatusOK || body != webIndex {
		t.Errorf("GET /tasks/12 = %d %q, want the entry page", status, body)
	}
}

func TestWebWithoutADatabaseHasNoAPI(t *testing.T) {
	addrs, _ := runWeb(t, fstest.MapFS{"index.html": {Data: []byte(webIndex)}}, slog.New(slog.DiscardHandler))
	for _, path := range []string{webapi.PathGraphQL, "/api/tasks/1/events"} {
		if status, body := fetch(t, "http://"+addrs[ServerWeb]+path); status != http.StatusServiceUnavailable ||
			body != `{"error":"API not configured"}` {
			t.Errorf("GET %s = %d %q, want 503 API not configured", path, status, body)
		}
	}
}

func TestWebWithoutABuildIsNotReady(t *testing.T) {
	// The servers' goroutines log while the test reads: a locked buffer.
	var logs syncBuffer
	addrs, _ := runWeb(t, fstest.MapFS{".gitkeep": {}}, untimedLog(&logs))
	if status, body := fetch(t, "http://"+addrs[ServerAdmin]+PathReadyz); status != http.StatusServiceUnavailable ||
		body != "web app not built" {
		t.Errorf("readyz = %d %q, want 503 web app not built", status, body)
	}
	if status, body := fetch(t, "http://"+addrs[ServerWeb]+"/"); status != http.StatusServiceUnavailable ||
		body != "web app not built" {
		t.Errorf("GET / = %d %q, want 503 web app not built", status, body)
	}
	if first, _, _ := strings.Cut(logs.String(), "\n"); first != `{"level":"WARN","msg":"web app not built: every page answers 503"}` {
		t.Errorf("first log line %q, want the not-built warning", first)
	}
}

func TestWebReportsABusyAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	for name, cfg := range map[string]config.Web{
		"admin listener: ": {ListenAddr: "127.0.0.1:0", AdminAddr: ln.Addr().String(), ShutdownGrace: testGrace},
		"web listener: ":   {ListenAddr: ln.Addr().String(), AdminAddr: "127.0.0.1:0", ShutdownGrace: testGrace},
	} {
		err := serveWeb(context.Background(), cfg, fstest.MapFS{}, nil, nil, slog.New(slog.DiscardHandler), nil)
		if err == nil || !strings.HasPrefix(err.Error(), name) {
			t.Errorf("busy %s: %v, want an error starting with it", name, err)
		}
	}
}

func TestWebServesTheEmbeddedBuild(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a := newAddrs(2)
	done := make(chan error, 1)
	go func() { done <- Web(ctx, webConfig(), slog.New(slog.DiscardHandler), a.on) }()
	addrs := a.wait(t, 2)
	status, _ := fetch(t, "http://"+addrs[ServerWeb]+"/")
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Web: %v", err)
	}
	// 200 with `npm run build` run in web/, 503 with only the placeholder.
	h, err := web.New(web.Dist())
	if err != nil {
		t.Fatal(err)
	}
	want := http.StatusOK
	if h.Built() != nil {
		want = http.StatusServiceUnavailable
	}
	if status != want {
		t.Fatalf("GET / of the embedded build = %d, want %d", status, want)
	}
}

func TestWebShutdownEndsOpenStreams(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{{ID: 1, Row: store.TaskRow{ID: 1001, Project: "gordon",
		Status: store.StatusRunning, Mode: store.ModeDo}}}}
	addrs, stop := runWebAPI(t, fstest.MapFS{"index.html": {Data: []byte(webIndex)}}, s, slog.New(slog.DiscardHandler))
	req, err := http.NewRequest(http.MethodGet, "http://"+addrs[ServerWeb]+"/api/tasks/1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(webapi.OwnerHeader, "eric")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	r := bufio.NewReader(resp.Body)
	if line, err := r.ReadString('\n'); err != nil || line != "retry: 3000\n" {
		t.Fatalf("first line %q (%v), want the retry", line, err)
	}
	// Without the shutdown hook, Shutdown waits out testGrace for the
	// stream and returns its deadline error.
	if err := stop(); err != nil {
		t.Fatalf("serveWeb returned %v with a stream open, want nil", err)
	}
	if _, err := io.ReadAll(r); err != nil {
		t.Fatalf("stream body after shutdown: %v, want its end", err)
	}
}

func TestWebStartsWithTheDatabaseDown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a := newAddrs(2)
	done := make(chan error, 1)
	cfg := webConfig()
	cfg.Owner = "eric"
	cfg.DatabaseURL = "postgres://u:p@127.0.0.1:1/db?connect_timeout=1"
	go func() { done <- Web(ctx, cfg, slog.New(slog.DiscardHandler), a.on) }()
	addrs := a.wait(t, 2)
	status, body := post(t, addrs[ServerWeb], "eric", "{ projects }")
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Web: %v", err)
	}
	if want := `{"errors":[{"message":"database unavailable","path":["projects"]}],"data":null}`; status != http.StatusOK ||
		body != want {
		t.Fatalf("query with the database down = %d %q, want 200 %s", status, body, want)
	}
}

// postAs sends a GraphQL query to addr with headers hdr ("Name: value").
func postAs(t *testing.T, addr, query string, hdr ...string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+webapi.PathGraphQL,
		strings.NewReader(`{"query":"`+query+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for _, kv := range hdr {
		k, v, _ := strings.Cut(kv, ": ")
		req.Header.Add(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(body))
}

// TestWebServesTokensOnTheirOwnListener: with GORDON_API_LISTEN_ADDR the
// API is also served on the token listener, to a token only and with no
// page of the app; the web listener still takes no token.
func TestWebServesTokensOnTheirOwnListener(t *testing.T) {
	s := &graphtest.Store{}
	cfg := webConfig()
	cfg.Owner = "eric"
	cfg.APIListenAddr = "127.0.0.1:0"
	addrs, stop := runWebConfig(t, cfg, fstest.MapFS{"index.html": {Data: []byte(webIndex)}}, s,
		slog.New(slog.DiscardHandler), 3)
	status, body := postAs(t, addrs[ServerWeb], `mutation { mintApiToken(name: \"tui\") { secret } }`,
		webapi.OwnerHeader+": eric")
	var minted struct {
		Data struct {
			MintAPIToken struct{ Secret string } `json:"mintApiToken"`
		}
	}
	if err := json.Unmarshal([]byte(body), &minted); status != http.StatusOK || err != nil || minted.Data.MintAPIToken.Secret == "" {
		t.Fatalf("mint on the web listener = %d %q", status, body)
	}
	bearer := "Authorization: Bearer " + minted.Data.MintAPIToken.Secret
	if status, body := postAs(t, addrs[ServerAPI], "{ projects }", bearer); status != http.StatusOK ||
		body != `{"data":{"projects":[]}}` {
		t.Errorf("token query = %d %q, want 200", status, body)
	}
	if status, _ := postAs(t, addrs[ServerWeb], "{ projects }", bearer); status != http.StatusUnauthorized {
		t.Errorf("token on the web listener = %d, want 401", status)
	}
	if status, _ := postAs(t, addrs[ServerAPI], "{ projects }", webapi.OwnerHeader+": eric"); status != http.StatusUnauthorized {
		t.Errorf("forward-auth header on the token listener = %d, want 401", status)
	}
	if status, _ := fetch(t, "http://"+addrs[ServerAPI]+"/"); status != http.StatusNotFound {
		t.Errorf("GET / on the token listener = %d, want 404", status)
	}
	// That 404 is the only GET answered 4xx: the token listener is timed too.
	const timed = `gordon_web_request_duration_seconds_count{method="GET",route="app",status="4xx"} 1`
	if _, body := fetch(t, "http://"+addrs[ServerAdmin]+PathMetrics); !strings.Contains(body, timed+"\n") {
		t.Errorf("metrics lack %s", timed)
	}
	if err := stop(); err != nil {
		t.Fatalf("serveWeb returned %v", err)
	}
}

// TestWebServesTheAppSiteAssociation: both listeners answer the iOS
// association file (the token listener for a route without forward-auth),
// though the build has none and the app hides dotted paths.
func TestWebServesTheAppSiteAssociation(t *testing.T) {
	cfg := webConfig()
	cfg.Owner = "eric"
	cfg.APIListenAddr = "127.0.0.1:0"
	addrs, _ := runWebConfig(t, cfg, fstest.MapFS{"index.html": {Data: []byte(webIndex)}}, &graphtest.Store{},
		slog.New(slog.DiscardHandler), 3)
	for _, server := range []string{ServerWeb, ServerAPI} {
		resp, err := http.Get("http://" + addrs[server] + web.AppSiteAssociationPath)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" ||
			!strings.Contains(string(body), `"appIDs":["`+web.AppID+`"]`) {
			t.Errorf("%s listener: GET %s = %d %q %q, want 200 application/json naming %s", server,
				web.AppSiteAssociationPath, resp.StatusCode, resp.Header.Get("Content-Type"), body, web.AppID)
		}
	}
}

// TestWebWarnsOnceWithoutTrustedProxies: the token listener without
// GORDON_API_TRUSTED_PROXIES starts, warning once that clients behind a
// proxy share one failure budget; with a trusted proxy, or no token
// listener, there is no warning.
func TestWebWarnsOnceWithoutTrustedProxies(t *testing.T) {
	proxies, err := intake.ParseProxies("10.42.0.0/16")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name      string
		listen    string
		proxies   intake.Proxies
		listeners int
		warnings  int
	}{
		{"no trusted proxy", "127.0.0.1:0", nil, 3, 1},
		{"trusted proxies", "127.0.0.1:0", proxies, 3, 0},
		{"no token listener", "", nil, 2, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			var log bytes.Buffer
			cfg := webConfig()
			cfg.Owner, cfg.APIListenAddr, cfg.APITrustedProxies = "eric", c.listen, c.proxies
			_, stop := runWebConfig(t, cfg, fstest.MapFS{"index.html": {Data: []byte(webIndex)}}, &graphtest.Store{},
				slog.New(slog.NewTextHandler(&log, nil)), c.listeners)
			if err := stop(); err != nil {
				t.Fatalf("serveWeb returned %v", err)
			}
			if n := strings.Count(log.String(), sharedFailureBudgetWarning); n != c.warnings {
				t.Fatalf("%d warnings in %q, want %d", n, log.String(), c.warnings)
			}
		})
	}
}

// TestWebWithoutTokenListenerMintsNone: unset, there is no third listener
// and minting is refused with its reason.
func TestWebWithoutTokenListenerMintsNone(t *testing.T) {
	s := &graphtest.Store{}
	addrs, _ := runWebAPI(t, fstest.MapFS{"index.html": {Data: []byte(webIndex)}}, s, slog.New(slog.DiscardHandler))
	if _, ok := addrs[ServerAPI]; ok {
		t.Fatal("a token listener started")
	}
	status, body := postAs(t, addrs[ServerWeb], `mutation { mintApiToken(name: \"tui\") { secret } }`,
		webapi.OwnerHeader+": eric")
	if status != http.StatusOK || !strings.Contains(body, graph.TokensOffReason) || len(s.Tokens) != 0 {
		t.Fatalf("mint = %d %q, want the off reason and no token", status, body)
	}
}

// TestWebTokensAgainstPostgres runs the web mode as the restricted web
// role with both listeners: a token minted through the forward-auth
// listener reads on the token listener, cannot mint, and is refused
// once revoked; the web listener never takes it.
func TestWebTokensAgainstPostgres(t *testing.T) {
	ownerURL := storetest.Database(t)
	webRole := "gordon_web_" + storetest.Random(t)
	storetest.Exec(t, ownerURL, "CREATE ROLE "+webRole+" LOGIN PASSWORD '"+rolePassword+"'")
	t.Cleanup(func() {
		storetest.Exec(t, ownerURL, "DROP OWNED BY "+webRole)
		storetest.Exec(t, storetest.AdminURL(t), "DROP ROLE IF EXISTS "+webRole)
	})
	if err := Migrate(context.Background(), config.Migrate{Common: config.Common{DatabaseURL: ownerURL},
		WebRole: webRole}, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	cfg := webConfig()
	cfg.Owner, cfg.APIListenAddr = "eric", "127.0.0.1:0"
	cfg.DatabaseURL = storetest.WithUser(t, ownerURL, webRole, rolePassword)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := newAddrs(3)
	done := make(chan error, 1)
	go func() { done <- Web(ctx, cfg, slog.New(slog.DiscardHandler), a.on) }()
	addrs := a.wait(t, 3)
	owner := webapi.OwnerHeader + ": eric"
	_, body := postAs(t, addrs[ServerWeb], `mutation { mintApiToken(name: \"tui\", expiresInDays: 7) { token { id } secret } }`, owner)
	var minted struct {
		Data struct {
			MintAPIToken struct{ Secret string } `json:"mintApiToken"`
		}
	}
	if err := json.Unmarshal([]byte(body), &minted); err != nil || minted.Data.MintAPIToken.Secret == "" {
		t.Fatalf("mint = %q", body)
	}
	bearer := "Authorization: Bearer " + minted.Data.MintAPIToken.Secret
	if status, body := postAs(t, addrs[ServerAPI], "{ projects }", bearer); status != http.StatusOK || body != `{"data":{"projects":[]}}` {
		t.Fatalf("token query = %d %q", status, body)
	}
	if _, body := postAs(t, addrs[ServerAPI], `mutation { mintApiToken(name: \"next\") { secret } }`, bearer, owner); !strings.Contains(body, graph.ErrForwardAuthOnly.Error()) {
		t.Fatalf("mint with the token = %q, want the refusal", body)
	}
	if status, _ := postAs(t, addrs[ServerWeb], "{ projects }", bearer); status != http.StatusUnauthorized {
		t.Fatalf("token on the web listener = %d, want 401", status)
	}
	if _, body := postAs(t, addrs[ServerWeb], `mutation { revokeApiToken(id: 1) { revokedAt } }`, owner); !strings.Contains(body, "revokedAt\":\"") {
		t.Fatalf("revoke = %q", body)
	}
	if status, _ := postAs(t, addrs[ServerAPI], "{ projects }", bearer); status != http.StatusUnauthorized {
		t.Fatalf("revoked token = %d, want 401", status)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Web: %v", err)
	}
}

func TestUsageReaderFollowsTheUsageDirectory(t *testing.T) {
	if r := usageReader(config.Web{}); r != nil {
		t.Fatalf("usageReader without a directory = %#v, want nil", r)
	}
	r := usageReader(config.Web{UsageDir: "/var/run/accounts", UsageEvery: time.Minute})
	p, ok := r.(*usage.Prober)
	if !ok || p.Dir != "/var/run/accounts" || p.Every != time.Minute || p.HTTP == nil || p.HTTP.Timeout != usage.Timeout {
		t.Fatalf("usageReader = %#v, want a Prober of /var/run/accounts every 1m with a %s timeout", r, usage.Timeout)
	}
}

func TestAPIConfigCarriesTheUsageReader(t *testing.T) {
	routing := profile.Config{Version: "v7"}
	proxies := intake.Proxies{netip.MustParsePrefix("10.0.0.0/8")}
	log := slog.New(slog.DiscardHandler)
	c := apiConfig(config.Web{Owner: "eric", Routing: routing, OnboardProject: "onboard",
		APITrustedProxies: proxies, UsageDir: "/var/run/accounts", UsageEvery: time.Minute,
		CoreChoices: map[string]int{"cores:8": 8}, MemoryChoices: map[string]string{"memory:16": "16Gi"},
		DefaultCoreChoice: "cores:8", DefaultMemoryChoice: "memory:16"}, true, log)
	p, ok := c.Usage.(*usage.Prober)
	if !ok || p.Dir != "/var/run/accounts" || c.Owner != "eric" || !c.TokensEnabled || c.Log != log {
		t.Fatalf("apiConfig = %#v, want eric's API with tokens, the log and a Prober of /var/run/accounts", c)
	}
	if !reflect.DeepEqual(c.Routing, routing) || c.OnboardProject != "onboard" || !reflect.DeepEqual(c.Proxies, proxies) {
		t.Fatalf("apiConfig = %#v, want routing %v, project onboard and proxies %v", c, routing.Version, proxies)
	}
	if !reflect.DeepEqual(c.Choices.Cores, map[string]int{"cores:8": 8}) ||
		!reflect.DeepEqual(c.Choices.Memory, map[string]string{"memory:16": "16Gi"}) {
		t.Fatalf("apiConfig choices = %+v, want cores:8 → 8 and memory:16 → 16Gi", c.Choices)
	}
	if c.Choices.DefaultCores != "cores:8" || c.Choices.DefaultMemory != "memory:16" {
		t.Fatalf("apiConfig default choices = %+v, want cores:8 and memory:16", c.Choices)
	}
	if c := apiConfig(config.Web{}, false, nil); c.Usage != nil || c.TokensEnabled {
		t.Fatalf("apiConfig without a usage directory = %#v, want no reader and no tokens", c)
	}
}

func TestRequestTimerTakesTheConfiguredThreshold(t *testing.T) {
	const slow = 250 * time.Millisecond
	m := metrics.New()
	log := slog.New(slog.DiscardHandler)
	tm := requestTimer(config.Web{SlowRequest: slow}, m, log)
	if tm.Slow != slow || tm.Log != log {
		t.Fatalf("requestTimer = Slow %v, Log %p, want %v and %p", tm.Slow, tm.Log, slow, log)
	}
	if tm.Requests != m.WebRequests || tm.Streams != m.WebStreams || tm.StreamsOpen != m.WebStreamsOpen {
		t.Fatal("requestTimer does not record into the web metrics")
	}
	if route, stream := tm.Classify(httptest.NewRequest(http.MethodPost, "/api/graphql", nil)); route != webapi.RouteGraphQL || stream {
		t.Fatalf("Classify(POST /api/graphql) = %q, %v, want %q, not a stream", route, stream, webapi.RouteGraphQL)
	}
}
