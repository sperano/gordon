package app

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/fonderie"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/intake"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/podlog/kube"
	"github.com/sperano/gordon/internal/pods"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/usage"
	"github.com/sperano/gordon/internal/web"
	"github.com/sperano/gordon/internal/webapi"
	"github.com/sperano/gordon/internal/webtiming"
)

// ServerWeb names the web mode's public listener.
const ServerWeb = "web"

// ServerAPI names the web mode's token listener: the API alone, for
// native clients with an API token.
const ServerAPI = "api"

// Timeouts of the web listener: it serves small static files and short
// queries; an event stream extends its write deadline at each event.
const (
	webReadTimeout  = 10 * time.Second
	webWriteTimeout = 30 * time.Second
)

// Web serves the embedded web app (web.Dist) until ctx ends.
// With a database URL it also serves the app's API (webapi) under
// webapi.Prefix, reading as the web role. It starts without the
// database answering (store.Connect): the API answers 503 until it does.
func Web(ctx context.Context, cfg config.Web, log *slog.Logger, onListen OnListen) error {
	if cfg.DatabaseURL == "" {
		log.Info("web API off: no database URL")
		return serveWeb(ctx, cfg, web.Dist(), nil, nil, log, onListen)
	}
	s, err := store.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer s.Close()
	pr, err := podReader(cfg, s, log)
	if err != nil {
		return err
	}
	return serveWeb(ctx, cfg, web.Dist(), s, pr, log, onListen)
}

// podReader is the pods page's reader of cfg.Pods, describing the pods
// from runs: nil (the page off) without cfg.Pods. It only builds the
// clients: nothing is read before the page asks.
func podReader(cfg config.Web, runs pods.Runs, log *slog.Logger) (graph.PodReader, error) {
	if cfg.Pods == nil {
		return nil, nil
	}
	rc := kube.RESTConfig(cfg.Pods.APIURL, cfg.Pods.TokenFile, cfg.Pods.CAFile)
	r, err := pods.New(rc, cfg.Pods.Namespace, runs, pods.SessionsOf(cfg.Routing.Projects), log)
	if err != nil {
		return nil, err
	}
	return r, nil
}

// serveWeb serves files as the web app and, when s is not nil, the API
// reading s (and the pods through pr, when not nil): both on the public listener, probes and metrics on the
// admin one (the requests of the others timed there, requestTimer), and with cfg.APIListenAddr the API alone on the token
// listener; its shutdown ends the API's event streams. With
// cfg.FonderieURL and the API it follows fonderie's build queues
// (buildsRelay) until ctx ends. Its only Kubernetes rights are pr's
// reads (the pods page, when configured, with the ServiceAccount token
// cfg.Pods names), and it holds no other token but fonderie's and the
// subscription accounts' it reads from
// cfg.UsageDir to ask their providers for their usage; readiness needs
// the app's entry page (not the database: the app still loads without
// it, and the API answers 503 meanwhile; nor fonderie: the builds say
// it is down).
func serveWeb(ctx context.Context, cfg config.Web, files fs.FS, s webapi.Store, pr graph.PodReader, log *slog.Logger,
	onListen OnListen) error {
	h, err := web.New(files)
	if err != nil {
		return err
	}
	if h.Built() != nil {
		log.Warn("web app not built: every page answers 503")
	}
	m := metrics.New()
	admin := &Admin{Check: h.Built, Metrics: m}
	timer := requestTimer(cfg, m, log)
	public, tokens := webServer(), webServer()
	tokensOn := s != nil && cfg.APIListenAddr != ""
	relay := buildsRelay(cfg, s, log)
	podsWithBuilds(pr, relay)
	ac := apiConfig(cfg, tokensOn, log)
	ac.StreamRefused = streamRefused(m)
	ac.Fonderie = fonderieOf(relay)
	ac.Pods = pr
	api := webAPI(s, ac, public, tokens)
	public.Handler = timer.Wrap(webMux(h, api.Handler()))
	tokens.Handler = timer.Wrap(tokenMux(api.TokenHandler()))
	listeners := []listener{{ServerAdmin, cfg.AdminAddr, adminServer(admin.Handler())}, {ServerWeb, cfg.ListenAddr, public}}
	if tokensOn {
		listeners = append(listeners, listener{ServerAPI, cfg.APIListenAddr, tokens})
		warnSharedFailureBudget(log, cfg.APITrustedProxies)
	}
	g := newGroup(ctx)
	if err := startAll(g, log, listeners, cfg.ShutdownGrace, onListen); err != nil {
		return err
	}
	g.Go(func(ctx context.Context) error {
		<-ctx.Done()
		admin.Drain()
		return nil
	})
	if relay != nil {
		g.Go(relay.Run)
	}
	log.Info("web started")
	return g.Wait()
}

// requestTimer times both listeners' requests into m, logging those
// slower than cfg.SlowRequest.
func requestTimer(cfg config.Web, m *metrics.Metrics, log *slog.Logger) *webtiming.Timer {
	return &webtiming.Timer{Requests: m.WebRequests, Streams: m.WebStreams, StreamsOpen: m.WebStreamsOpen,
		Slow: cfg.SlowRequest, Log: log, Classify: webapi.Route}
}

// streamRefused counts a refused event stream of route in m.
func streamRefused(m *metrics.Metrics) func(route string) {
	return func(route string) { m.WebStreamsRefused.WithLabelValues(route).Inc() }
}

// buildsRelay is the relay of fonderie's build queues the API serves:
// nil without fonderie's URL or without the API. Its token file is read
// on every call, so a rotated token applies without a restart.
func buildsRelay(cfg config.Web, s webapi.Store, log *slog.Logger) *fonderie.Relay {
	if cfg.FonderieURL == "" || s == nil {
		return nil
	}
	c := &fonderie.Client{BaseURL: cfg.FonderieURL, Token: fonderie.TokenFile(cfg.FonderieTokenFile)}
	return fonderie.NewRelay(c, nil, log)
}

// podsWithBuilds has pr, when it is a pods.Reader, describe image-build
// pods from relay's builds; without a relay they stay runs by name.
func podsWithBuilds(pr graph.PodReader, relay *fonderie.Relay) {
	if r, ok := pr.(*pods.Reader); ok && relay != nil {
		r.Builds = relay
	}
}

// fonderieOf is relay as the API takes it: a nil interface without one.
func fonderieOf(relay *fonderie.Relay) graph.Fonderie {
	if relay == nil {
		return nil
	}
	return relay
}

// sharedFailureBudgetWarning is logged at start when the token listener
// trusts no proxy: valid for a listener clients reach directly, but
// behind a gateway every client then has the gateway's address.
const sharedFailureBudgetWarning = "token listener without GORDON_API_TRUSTED_PROXIES: every client behind a proxy " +
	"shares the proxy's failed-authentication budget (its failures can make the others answer 429)"

// warnSharedFailureBudget logs sharedFailureBudgetWarning when proxies
// is empty. It does not refuse to start: a listener on the LAN, reached
// directly, needs no trusted proxy.
func warnSharedFailureBudget(log *slog.Logger, proxies intake.Proxies) {
	if len(proxies) == 0 {
		log.Warn(sharedFailureBudgetWarning)
	}
}

// apiConfig is the API's configuration from cfg, the token listener on
// when tokensOn.
func apiConfig(cfg config.Web, tokensOn bool, log *slog.Logger) webapi.Config {
	return webapi.Config{Owner: cfg.Owner, Routing: cfg.Routing, OnboardProject: cfg.OnboardProject,
		TokensEnabled: tokensOn, Proxies: cfg.APITrustedProxies, Usage: usageReader(cfg), Log: log,
		Choices: graph.Choices{Cores: cfg.CoreChoices, Memory: cfg.MemoryChoices,
			DefaultCores: cfg.DefaultCoreChoice, DefaultMemory: cfg.DefaultMemoryChoice}}
}

// usageReader is the accounts' usage probe of cfg, nil (null usage)
// without its token directory.
func usageReader(cfg config.Web) graph.UsageReader {
	if cfg.UsageDir == "" {
		return nil
	}
	return &usage.Prober{Dir: cfg.UsageDir, Every: cfg.UsageEvery, HTTP: &http.Client{Timeout: usage.Timeout}}
}

// listener is a server to start on its address.
type listener struct {
	name, addr string
	srv        *http.Server
}

// startAll starts each listener in g, in order; on a failure it stops
// the ones started and returns the error.
func startAll(g *group, log *slog.Logger, listeners []listener, grace time.Duration, onListen OnListen) error {
	for _, l := range listeners {
		if err := start(g, log, l.name, l.addr, l.srv, grace, onListen); err != nil {
			g.cancel()
			g.Wait() //nolint:errcheck // reporting the listener error
			return err
		}
	}
	return nil
}

// webServer is a web mode listener's server, its handler to set.
func webServer() *http.Server {
	return &http.Server{ReadHeaderTimeout: readHeaderTimeout, ReadTimeout: webReadTimeout,
		WriteTimeout: webWriteTimeout, IdleTimeout: idleTimeout, MaxHeaderBytes: maxHeaderBytes}
}

// apiHandlers are the API's handlers for each listener.
type apiHandlers interface {
	Handler() http.Handler
	TokenHandler() http.Handler
}

// offAPI is the API of the mode without a database: every request 503.
type offAPI struct{}

func (offAPI) Handler() http.Handler      { return webapi.Off() }
func (offAPI) TokenHandler() http.Handler { return webapi.Off() }

// *store.Store must serve what webAPI asserts it does: a signature that
// drifts would turn the attachments and uploads off without a word.
var (
	_ webapi.Attachments = (*store.Store)(nil)
	_ webapi.Uploads     = (*store.Store)(nil)
)

// webAPI is the API of c reading s (offAPI when s is nil): one API for
// both listeners, so its bounds are shared, its streams ended by either
// server's shutdown.
func webAPI(s webapi.Store, c webapi.Config, servers ...*http.Server) apiHandlers {
	if s == nil {
		return offAPI{}
	}
	c.Store = s
	c.Chat, _ = s.(webapi.Chat)
	// *store.Store serves the attachments and stores the uploads too; a
	// test's store may not.
	c.Attachments, _ = s.(webapi.Attachments)
	c.Uploads, _ = s.(webapi.Uploads)
	a := webapi.New(c)
	for _, srv := range servers {
		srv.RegisterOnShutdown(a.Shutdown)
	}
	return a
}

// tokenMux routes webapi.Prefix to api and nothing else: the token
// listener serves no page of the app.
func tokenMux(api http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(webapi.Prefix, api)
	mux.HandleFunc("/", http.NotFound)
	return mux
}

// webMux routes webapi.Prefix to api and the rest to app.
func webMux(app, api http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", app)
	mux.Handle(webapi.Prefix, api)
	mux.Handle(webapi.PathChat, api)
	return mux
}
