package app

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/web"
	"github.com/sperano/gordon/internal/webapi"
)

// ServerWeb names the web mode's public listener.
const ServerWeb = "web"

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
		return serveWeb(ctx, cfg, web.Dist(), nil, log, onListen)
	}
	s, err := store.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer s.Close()
	return serveWeb(ctx, cfg, web.Dist(), s, log, onListen)
}

// serveWeb serves files as the web app and, when s is not nil, the API
// reading s: both on the public listener, probes and metrics on the
// admin one; its shutdown ends the API's event streams. It holds no
// token or Kubernetes right; readiness needs the app's entry page (not the database: the app still loads without it,
// and the API answers 503 meanwhile).
func serveWeb(ctx context.Context, cfg config.Web, files fs.FS, s graph.Store, log *slog.Logger, onListen OnListen) error {
	h, err := web.New(files)
	if err != nil {
		return err
	}
	if h.Built() != nil {
		log.Warn("web app not built: every page answers 503")
	}
	admin := &Admin{Check: h.Built, Metrics: metrics.New()}
	public := &http.Server{ReadHeaderTimeout: readHeaderTimeout, ReadTimeout: webReadTimeout,
		WriteTimeout: webWriteTimeout, IdleTimeout: idleTimeout, MaxHeaderBytes: maxHeaderBytes}
	public.Handler = webMux(h, webAPI(public, s, webapi.Config{Owner: cfg.Owner, Projects: cfg.Projects,
		ParallelProjects: cfg.ParallelProjects, FanOutProjects: cfg.FanOutProjects, Log: log}))
	g := newGroup(ctx)
	if err := start(g, log, ServerAdmin, cfg.AdminAddr, adminServer(admin.Handler()), cfg.ShutdownGrace, onListen); err != nil {
		g.cancel()
		return err
	}
	if err := start(g, log, ServerWeb, cfg.ListenAddr, public, cfg.ShutdownGrace, onListen); err != nil {
		g.cancel()
		g.Wait() //nolint:errcheck // reporting the listener error
		return err
	}
	g.Go(func(ctx context.Context) error {
		<-ctx.Done()
		admin.Drain()
		return nil
	})
	log.Info("web started")
	return g.Wait()
}

// webAPI is the API of c reading s (webapi.Off when s is nil), its
// streams ended by srv's shutdown.
func webAPI(srv *http.Server, s graph.Store, c webapi.Config) http.Handler {
	if s == nil {
		return webapi.Off()
	}
	c.Store = s
	// *store.Store serves the attachments too; a test's store may not.
	c.Attachments, _ = s.(webapi.Attachments)
	a := webapi.New(c)
	srv.RegisterOnShutdown(a.Shutdown)
	return a.Handler()
}

// webMux routes webapi.Prefix to api and the rest to app.
func webMux(app, api http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", app)
	mux.Handle(webapi.Prefix, api)
	return mux
}
