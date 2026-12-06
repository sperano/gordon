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
// webapi.Prefix, reading as the web role.
func Web(ctx context.Context, cfg config.Web, log *slog.Logger, onListen OnListen) error {
	if cfg.DatabaseURL == "" {
		log.Info("web API off: no database URL")
		return serveWeb(ctx, cfg, web.Dist(), nil, log, onListen)
	}
	s, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer s.Close()
	return serveWeb(ctx, cfg, web.Dist(), s, log, onListen)
}

// serveWeb serves files as the web app and, when s is not nil, the API
// reading s: both on the public listener, probes and metrics on the
// admin one. It holds no token or Kubernetes right; readiness needs the
// app's entry page (not the database: the app still loads without it,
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
	public := &http.Server{Handler: webMux(h, s, cfg.Owner, log), ReadHeaderTimeout: readHeaderTimeout, ReadTimeout: webReadTimeout,
		WriteTimeout: webWriteTimeout, IdleTimeout: idleTimeout, MaxHeaderBytes: maxHeaderBytes}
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

// webMux routes webapi.Prefix to the API reading s (webapi.Off when s is
// nil) and the rest to the app.
func webMux(app http.Handler, s graph.Store, owner string, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", app)
	api := webapi.Off()
	if s != nil {
		api = webapi.New(webapi.Config{Store: s, Owner: owner, Log: log}).Handler()
	}
	mux.Handle(webapi.Prefix, api)
	return mux
}
