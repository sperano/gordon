package ghlife

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// BoundsStore reads what the conflict runs' bounds count.
type BoundsStore interface {
	RunsInFlight(ctx context.Context, family, deliveryPrefix string) (int, error)
	GitHubRateLimits(ctx context.Context) ([]store.GitHubRateLimit, error)
}

// ConflictBounds are the conflict runs' bounds (GORDON_CONFLICT_MAX_RUNS,
// GORDON_CONFLICT_RATE_FLOOR) as the sibling trial merges and branch
// updates share them: none is made while the conflict runs in flight
// fill MaxRuns or the stored core budget is below RateFloor before its
// reset.
type ConflictBounds struct {
	Store     BoundsStore
	MaxRuns   int
	RateFloor int
	// Delay is how long a held write waits before it is tried again
	// (<= 0: the outbox's DeferDelay).
	Delay time.Duration
	Now   func() time.Time
}

func (b *ConflictBounds) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

// lowBudget is the core budget of limits below floor before its reset,
// if one is: a reading whose reset passed holds nothing back.
func lowBudget(limits []store.GitHubRateLimit, floor int, now time.Time) (store.GitHubRateLimit, bool) {
	for _, l := range limits {
		if l.Resource == rateResource && l.Remaining < floor && l.ResetsAt.After(now) {
			return l, true
		}
	}
	return store.GitHubRateLimit{}, false
}

// hold is nil when a sibling write may be made now, else a Deferred
// error naming the bound that holds it (not a failed attempt). Nil
// bounds hold nothing.
func (b *ConflictBounds) hold(ctx context.Context) error {
	if b == nil {
		return nil
	}
	if b.RateFloor > 0 {
		limits, err := b.Store.GitHubRateLimits(ctx)
		if err != nil {
			return fmt.Errorf("github rate limits: %w", err)
		}
		if l, low := lowBudget(limits, b.RateFloor, b.now()); low {
			return outcome.Deferred(fmt.Errorf("GitHub core budget %d below its floor %d until %s", l.Remaining,
				b.RateFloor, l.ResetsAt.UTC().Format(time.RFC3339)), DeferRateFloor, b.Delay)
		}
	}
	if b.MaxRuns <= 0 {
		return nil
	}
	n, err := b.Store.RunsInFlight(ctx, string(run.PRConflict), conflictDeliveryPrefix)
	if err != nil {
		return fmt.Errorf("conflict runs in flight: %w", err)
	}
	if n >= b.MaxRuns {
		return outcome.Deferred(errors.New("conflict runs at their cap"), DeferCap, b.Delay)
	}
	return nil
}
