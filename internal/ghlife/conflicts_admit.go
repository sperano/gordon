package ghlife

import (
	"context"
	"fmt"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// conflictGUIDPrefix leads a conflict delivery's id, and with it its key
// (conflictDeliveryPrefix): what tells a queued conflict in the inbox.
const (
	conflictGUIDPrefix     = "gordon-conflict/"
	conflictDeliveryPrefix = event.GitHubDeliveryKeyPrefix + conflictGUIDPrefix
)

// rateResource is the budget RateFloor guards: the REST API's, which the
// agents' gh and git calls and the image builds spend.
const rateResource = "core"

// unbounded is room's answer when MaxRuns is off.
const unbounded = -1

// Conflict deferral reasons, the deferrals metric's label.
const (
	DeferRateFloor = "rate_floor"
	DeferCap       = "cap"
)

// room is how many conflicts a pass may queue: none while the stored
// core budget is below RateFloor before its reset, else MaxRuns less the
// conflict runs in flight (unbounded when MaxRuns is off). A pass with
// no room reads nothing from GitHub: the next one finds the conflicts
// again, so a deferral is not a failure.
func (c *ConflictReconciler) room(ctx context.Context, repo string) (int, error) {
	low, err := c.belowFloor(ctx, repo)
	if err != nil || low {
		return 0, err
	}
	if c.MaxRuns <= 0 {
		return unbounded, nil
	}
	n, err := c.Store.RunsInFlight(ctx, string(run.PRConflict), conflictDeliveryPrefix)
	if err != nil {
		return 0, fmt.Errorf("conflict runs in flight: %w", err)
	}
	if n >= c.MaxRuns {
		c.deferred(DeferCap)
		c.Log.Info("conflict runs deferred: at their cap", "repository", repo, "in_flight", n, "max", c.MaxRuns)
		return 0, nil
	}
	return c.MaxRuns - n, nil
}

// belowFloor reports whether the stored core budget has fewer than
// RateFloor requests left and has not reset yet. A reading whose reset
// passed says nothing of the new window: it holds nothing back.
func (c *ConflictReconciler) belowFloor(ctx context.Context, repo string) (bool, error) {
	if c.RateFloor <= 0 {
		return false, nil
	}
	limits, err := c.Store.GitHubRateLimits(ctx)
	if err != nil {
		return false, fmt.Errorf("github rate limits: %w", err)
	}
	for _, l := range limits {
		if l.Resource == rateResource && l.Remaining < c.RateFloor && l.ResetsAt.After(c.now()) {
			c.deferred(DeferRateFloor)
			c.Log.Info("conflict runs deferred: GitHub budget below its floor", "repository", repo,
				"remaining", l.Remaining, "floor", c.RateFloor, "resets_at", l.ResetsAt)
			return true, nil
		}
	}
	return false, nil
}

// unstored are ds without the deliveries the inbox holds already: one
// still pending is counted in flight, and Enqueue would not store it
// again, so it must not take a slot from a new one.
func (c *ConflictReconciler) unstored(ctx context.Context, ds []store.Delivery) ([]store.Delivery, error) {
	if len(ds) == 0 {
		return ds, nil
	}
	keys := make([]string, 0, len(ds))
	for _, d := range ds {
		keys = append(keys, d.DeliveryKey)
	}
	stored, err := c.Store.DeliveriesStored(ctx, keys)
	if err != nil {
		return nil, fmt.Errorf("conflict deliveries stored: %w", err)
	}
	return slices.DeleteFunc(ds, func(d store.Delivery) bool { return stored[d.DeliveryKey] }), nil
}

// admit keeps the first room deliveries (all when unbounded); the others
// wait for a later pass.
func (c *ConflictReconciler) admit(ds []store.Delivery, room int, repo string) []store.Delivery {
	if room == unbounded || len(ds) <= room {
		return ds
	}
	c.deferred(DeferCap)
	c.Log.Info("conflict runs deferred: at their cap", "repository", repo, "queued", room, "deferred", len(ds)-room,
		"max", c.MaxRuns)
	return ds[:room]
}

func (c *ConflictReconciler) deferred(reason string) {
	c.Metrics.ConflictReconcileDeferrals.WithLabelValues(reason).Inc()
}
