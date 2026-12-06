package app

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/web"
)

// ServerWeb names the web mode's public listener.
const ServerWeb = "web"

// Timeouts of the web listener: it serves small static files only.
const (
	webReadTimeout  = 10 * time.Second
	webWriteTimeout = 30 * time.Second
)

// Web serves the embedded web app (web.Dist) until ctx ends.
func Web(ctx context.Context, cfg config.Web, log *slog.Logger, onListen OnListen) error {
	return serveWeb(ctx, cfg, web.Dist(), log, onListen)
}

// serveWeb serves files as the web app: the app on the public listener,
// probes and metrics on the admin one. It holds no database, token or
// Kubernetes right; readiness needs the app's entry page.
func serveWeb(ctx context.Context, cfg config.Web, files fs.FS, log *slog.Logger, onListen OnListen) error {
	h, err := web.New(files)
	if err != nil {
		return err
	}
	if h.Built() != nil {
		log.Warn("web app not built: every page answers 503")
	}
	admin := &Admin{Check: h.Built, Metrics: metrics.New()}
	public := &http.Server{Handler: h, ReadHeaderTimeout: readHeaderTimeout, ReadTimeout: webReadTimeout,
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
