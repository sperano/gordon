// Package app runs Gordon's modes: the public receiver, the worker, the
// web app and the migrator. Each mode serves its health, readiness and metrics on a
// separate admin listener, so the public port exposes only the webhooks.
package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/store"
)

// readyTimeout bounds one readiness check's database round trips.
const readyTimeout = 2 * time.Second

// Schema is what readiness checks on the store.
type Schema interface {
	Ping(ctx context.Context) error
	SchemaVersions(ctx context.Context) (store.Versions, error)
}

// Admin routes, each also served under VersionPrefix. The unversioned
// paths stay until the deployment's probes and scrape point at the
// versioned ones.
const (
	VersionPrefix = "/v1"
	PathHealthz   = "/healthz"
	PathReadyz    = "/readyz"
	PathMetrics   = "/metrics"
)

// Admin serves /healthz, /readyz and /metrics, and the same under /v1/.
type Admin struct {
	// Store is the database readiness checks; nil in a mode without one.
	Store Schema
	// Check, when set, is one more readiness condition: its error is the
	// 503's text.
	Check    func() error
	Metrics  *metrics.Metrics
	draining atomic.Bool
}

// Drain makes readiness fail from now on, so the Service stops routing
// to this pod while it finishes.
func (a *Admin) Drain() { a.draining.Store(true) }

// Handler is the admin mux.
func (a *Admin) Handler() http.Handler {
	routes := map[string]http.Handler{
		PathHealthz: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { text(w, http.StatusOK, "ok") }),
		PathReadyz:  http.HandlerFunc(a.ready),
		PathMetrics: promhttp.HandlerFor(a.Metrics.Registry, promhttp.HandlerOpts{}),
	}
	mux := http.NewServeMux()
	for path, h := range routes {
		mux.Handle("GET "+path, h)
		mux.Handle("GET "+VersionPrefix+path, h)
	}
	return mux
}

// ready is 200 while not draining, Check passes and, with a Store, the
// database answers and each migration track's schema is at least this
// binary's (migrations are additive).
func (a *Admin) ready(w http.ResponseWriter, r *http.Request) {
	if a.draining.Load() {
		text(w, http.StatusServiceUnavailable, "draining")
		return
	}
	if a.Check != nil {
		if err := a.Check(); err != nil {
			text(w, http.StatusServiceUnavailable, err.Error())
			return
		}
	}
	if a.Store == nil {
		text(w, http.StatusOK, "ready")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
	defer cancel()
	if err := a.Store.Ping(ctx); err != nil {
		text(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	v, err := a.Store.SchemaVersions(ctx)
	if errors.Is(err, store.ErrUnmigrated) {
		text(w, http.StatusServiceUnavailable, "schema not migrated")
		return
	}
	if err != nil {
		text(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	if want := store.LatestVersions(); v.V1 < want.V1 {
		text(w, http.StatusServiceUnavailable, fmt.Sprintf("schema version %d, want %d", v.V1, want.V1))
		return
	} else if v.V2 < want.V2 {
		text(w, http.StatusServiceUnavailable, fmt.Sprintf("schema v2 version %d, want %d", v.V2, want.V2))
		return
	}
	text(w, http.StatusOK, "ready")
}

func text(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintln(w, msg)
}
