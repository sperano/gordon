package alerttriage

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// Store runs a pass's transaction (store.Store.AlertPass).
type Store interface {
	AlertPass(ctx context.Context, now time.Time, labels store.AlertLabels, author string,
		plan func(store.AlertSnapshot) store.AlertPlan) (store.AlertPassed, error)
}

// Pass is the alert pass, one of the reconciler's passes.
type Pass struct {
	Store    Store
	Settings Settings
	// Author signs the notices: Gordon's own user.
	Author  string
	Now     func() time.Time
	Metrics *metrics.Metrics
	Log     *slog.Logger
}

// Once runs one alert pass.
func (p *Pass) Once(ctx context.Context) error {
	var planned Planned
	done, err := p.Store.AlertPass(ctx, p.Now().UTC(),
		store.AlertLabels{Triage: route.ClusterTriageLabel, NoAgent: p.Settings.NoAgentLabel}, p.Author,
		func(snap store.AlertSnapshot) store.AlertPlan {
			planned = Plan(p.Settings, snap)
			return planned.AlertPlan
		})
	if err != nil {
		p.Metrics.AlertTriagePasses.WithLabelValues(metrics.AlertPassError).Inc()
		p.Log.Warn("alert pass failed", "error", err)
		return err
	}
	p.Metrics.AlertTriagePasses.WithLabelValues(metrics.AlertPassOK).Inc()
	p.report(planned, done)
	return nil
}

// report counts and logs what a pass did.
func (p *Pass) report(planned Planned, done store.AlertPassed) {
	p.Metrics.AlertCausesQueued.Set(float64(done.Waiting))
	for _, n := range done.Notices {
		p.Metrics.AlertComments.WithLabelValues(n.Kind).Inc()
		p.Log.Info("alert notice recorded", "kind", n.Kind, "task", n.Task, "key", n.Key)
	}
	for _, key := range slices.Sorted(maps.Keys(planned.Skipped)) {
		p.Log.Info("alert cause starts no run", "cause", key, "reason", planned.Skipped[key])
	}
	if planned.Deferred {
		p.Metrics.AlertTriageDeferrals.Inc()
		p.Log.Warn("alert triage at its daily run limit; causes stay queued", "waiting", done.Waiting,
			"limit", p.Settings.RunsPerDay)
	}
	if done.Pruned != 0 {
		p.Log.Info("resolved alert firings pruned", "firings", done.Pruned)
	}
	for _, l := range done.Links {
		p.Log.Info("alert batch task linked", "task", l.Task, "linked", l.Other)
	}
	for _, task := range done.Closed {
		p.Log.Info("alert batch task closed", "task", task)
	}
	if done.Batch != 0 {
		p.Metrics.AlertTriageRuns.Inc()
		p.Log.Info("alert batch queued", "batch", done.Batch, "task", done.Task, "causes", planned.Batch.Causes)
	}
}
