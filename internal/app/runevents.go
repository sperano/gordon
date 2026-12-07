package app

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/runstream"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// runEvents is the run event follower, nil without Lucarne's API URL.
// Its HTTP client bounds the wait for an answer's headers, never a
// whole stream (the follower's idle bound does).
func runEvents(cfg config.Worker, s *store.Store, m *metrics.Metrics, log *slog.Logger) *runstream.Manager {
	c := cfg.RunEvents
	if c.LucarneAPIURL == "" {
		return nil
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = cfg.UpstreamTimeout
	lucarne := &runstream.Client{BaseURL: c.LucarneAPIURL, Cluster: cfg.Lifecycle.LucarneCluster,
		Namespace: route.KelosNamespace, HTTP: &http.Client{Transport: transport}}
	return &runstream.Manager{Store: s,
		Follower: &runstream.Follower{Lucarne: lucarne, Store: s, TTL: cfg.LeaseTTL, Caps: runstream.DefaultCaps,
			Idle: runstream.DefaultIdle},
		Owner: cfg.ID, Max: c.Followers, RetryWait: runstream.DefaultRetryWait, Retention: c.Retention,
		Metrics: m, Log: log.With("pass", "run-events")}
}

// startRunEvents follows the runs' Lucarne streams in g, when it is on;
// once g ends it waits for the follows to give their leases up.
func startRunEvents(g *group, cfg config.Worker, s *store.Store, m *metrics.Metrics, log *slog.Logger) {
	re := runEvents(cfg, s, m, log)
	if re == nil {
		return
	}
	g.Go(func(ctx context.Context) error {
		worker.Every(ctx, runstream.ClaimInterval, re.Tick)
		re.Wait()
		return nil
	})
}
