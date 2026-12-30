package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/store"
)

// Reconcile results, the reconcile_runs_total result label.
const (
	ReconcileOK    = "ok"
	ReconcileError = "error"
)

// Pass is one more step of each reconciliation (the Kelos run observer,
// the limit restarts).
type Pass interface {
	Once(ctx context.Context) error
}

// Reconciler is the periodic upkeep of the queues: it releases the leases
// of crashed or stalled workers (a running action becomes ambiguous, to be
// recovered), cancels the pending actions whose prerequisite failed or was
// cancelled, refreshes the queue depth and age gauges, drops stored
// bodies and built Tasks, agent sessions and the web app's page views,
// past their retention, then
// runs its Passes. A
// failed pass does not stop the next one; the run fails if any did.
type Reconciler struct {
	Store         *store.Store
	BodyRetention time.Duration
	// SessionRetention is the agent sessions' retention; 0 keeps them.
	SessionRetention time.Duration
	// DeadLetterRetention is how long a dead-lettered action counts in
	// the queue gauges (store.QueueStats); 0 counts it for good.
	DeadLetterRetention time.Duration
	Passes              []Pass
	Metrics             *metrics.Metrics
	Log                 *slog.Logger
	// Now is the clock the page views' retention counts from (time.Now
	// when nil).
	Now func() time.Time
}

// Once runs one reconciliation.
func (r *Reconciler) Once(ctx context.Context) error {
	start := time.Now()
	err := r.run(ctx)
	r.Metrics.ReconcileDuration.Observe(time.Since(start).Seconds())
	if err != nil {
		r.Metrics.Reconciles.WithLabelValues(ReconcileError).Inc()
		r.Log.Warn("reconcile failed", "error", err)
		return err
	}
	r.Metrics.Reconciles.WithLabelValues(ReconcileOK).Inc()
	r.Metrics.ReconcileLastSuccess.SetToCurrentTime()
	return nil
}

func (r *Reconciler) run(ctx context.Context) error {
	errs := []error{r.upkeep(ctx)}
	for _, p := range r.Passes {
		errs = append(errs, p.Once(ctx))
	}
	return errors.Join(errs...)
}

// upkeep runs each housekeeping step whatever another's outcome, so one
// failing query skips neither the metrics nor retention; it returns every
// step's error.
func (r *Reconciler) upkeep(ctx context.Context) error {
	return errors.Join(r.expireLeases(ctx), r.cancelOrphans(ctx), r.queueStats(ctx), r.checkStats(ctx), r.prune(ctx))
}

func (r *Reconciler) expireLeases(ctx context.Context) error {
	inbox, actions, err := r.Store.ExpireLeases(ctx)
	if err != nil {
		return err
	}
	r.Metrics.LeasesExpired.WithLabelValues(store.QueueInbox).Add(float64(inbox))
	r.Metrics.LeasesExpired.WithLabelValues(store.QueueActions).Add(float64(actions))
	if inbox+actions > 0 {
		r.Log.Warn("released expired leases", "inbox", inbox, "actions", actions)
	}
	return nil
}

// cancelOrphans cancels the actions waiting for one that will never be
// done.
func (r *Reconciler) cancelOrphans(ctx context.Context) error {
	n, err := r.Store.CancelOrphans(ctx)
	if n > 0 {
		r.Log.Info("cancelled actions whose prerequisite failed or was cancelled", "actions", n)
	}
	return err
}

func (r *Reconciler) queueStats(ctx context.Context) error {
	stats, err := r.Store.QueueStats(ctx, r.DeadLetterRetention)
	if err != nil {
		return err
	}
	r.Metrics.SetQueues(stats)
	return nil
}

// checkStats sets the gauge of check runs open too long.
func (r *Reconciler) checkStats(ctx context.Context) error {
	review, other, err := r.Store.LongOpenChecks(ctx)
	if err != nil {
		return err
	}
	r.Metrics.SetLongOpenChecks(review, other)
	return nil
}

// prune runs each retention whatever another's outcome.
func (r *Reconciler) prune(ctx context.Context) error {
	return errors.Join(r.pruneBodies(ctx), r.pruneSessions(ctx), r.pruneChecks(ctx), r.prunePageViews(ctx),
		r.pruneAskDeliveries(ctx))
}

// pruneAskDeliveries settles the ask deliveries an older worker ended
// without marking them (store.Store.SettleAskDeliveries), then deletes
// those answered past store.AskUploadGrace: nothing accepts their tokens
// any more.
func (r *Reconciler) pruneAskDeliveries(ctx context.Context) error {
	if _, _, err := r.Store.SettleAskDeliveries(ctx); err != nil {
		return err
	}
	_, err := r.Store.PruneAskDeliveries(ctx, store.AskUploadGrace)
	return err
}

// prunePageViews deletes the web app's page views past
// pageview.RetentionDays.
func (r *Reconciler) prunePageViews(ctx context.Context) error {
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	_, err := r.Store.PrunePageViews(ctx, now())
	return err
}

// pruneChecks deletes the unfinished check runs no readiness read
// renewed lately.
func (r *Reconciler) pruneChecks(ctx context.Context) error {
	_, err := r.Store.PruneUnfinishedChecks(ctx)
	return err
}

func (r *Reconciler) pruneBodies(ctx context.Context) error {
	if r.BodyRetention <= 0 {
		return nil
	}
	n, bodiesErr := r.Store.PruneBodies(ctx, r.BodyRetention)
	r.Metrics.BodiesPruned.Add(float64(n))
	n, tasksErr := r.Store.PruneTasks(ctx, r.BodyRetention)
	r.Metrics.BodiesPruned.Add(float64(n))
	return errors.Join(bodiesErr, tasksErr)
}

func (r *Reconciler) pruneSessions(ctx context.Context) error {
	if r.SessionRetention <= 0 {
		return nil
	}
	n, err := r.Store.PruneSessions(ctx, r.SessionRetention)
	r.Metrics.SessionsPruned.Add(float64(n))
	return err
}
