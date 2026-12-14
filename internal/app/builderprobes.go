package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/builders"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// builderProbeMonitor probes the configured BuildKit builders with the
// certificate of GORDON_BUILDKIT_CERT_DIR and records them in s; nil
// while the probes are off.
func builderProbeMonitor(cfg config.BuilderProbes, s builders.Recorder, log *slog.Logger) *builders.Monitor {
	if !cfg.On() {
		return nil
	}
	return builders.NewMonitor(cfg.Servers, builders.NewClientProber(cfg.CertDir, log), s, wallClock{}, log)
}

// clearBuilderProbes deletes every recorded probe, so a web page never
// shows the builders of probes since turned off.
func clearBuilderProbes(ctx context.Context, s builders.Recorder, log *slog.Logger) {
	if _, err := s.RecordBuilderProbes(ctx, nil); err != nil && ctx.Err() == nil {
		log.Warn("clearing the builder probes failed", "err", err)
	}
}

// startBuilderProbes runs a probe round in g every
// GORDON_BUILDER_PROBE_INTERVAL when the probes are on, or clears the
// recorded probes once when they are off.
func startBuilderProbes(g *group, cfg config.Worker, s *store.Store, log *slog.Logger) {
	startBuilderProbesEvery(g, cfg.BuilderProbes, s, log, worker.Every)
}

// everyFunc runs fn every interval until ctx ends: worker.Every but in
// tests.
type everyFunc func(ctx context.Context, interval time.Duration, fn func(context.Context))

func startBuilderProbesEvery(g *group, cfg config.BuilderProbes, s *store.Store, log *slog.Logger, every everyFunc) {
	log = log.With("pass", "builder-probes")
	m := builderProbeMonitor(cfg, s, log)
	if m == nil {
		g.Go(func(ctx context.Context) error {
			clearBuilderProbes(ctx, s, log)
			return nil
		})
		return
	}
	g.Go(func(ctx context.Context) error {
		every(ctx, cfg.Interval, m.ProbeAll)
		return nil
	})
}
