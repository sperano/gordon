package worker

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/metrics"
)

// LimitLongRunning is the deferred_total limit label of a full budget of
// long-running actions.
const LimitLongRunning = "long-running"

// longRunningKey is the long-running budget's one Limiter key.
const longRunningKey = "long-running"

// fastReservedSlots is how many of the outbox's slots the long-running
// kinds may never take, so a quick write is never queued behind them
// (none is reserved when Concurrency is this or less).
const fastReservedSlots = 1

// longRunningKinds are the actions that typically take tens of seconds:
// a message to a Kelos Session waits for the Session to resume and
// answer, the global Session's replacement for its new Session, a Task
// submission (a run's or a build's) for Kelos's admission.
// A claim skips them while their budget is full (skippedKinds).
var longRunningKinds = []action.Kind{
	action.AskSession, action.ChatSession, action.ReplaceGlobalSession, action.SubmitTask, action.CreateBuildTask,
}

func isLongRunning(kind action.Kind) bool { return slices.Contains(longRunningKinds, kind) }

// longRunningBudget is how many long-running actions concurrency slots
// may hold at once: all but fastReservedSlots, at least one.
func longRunningBudget(concurrency int) int {
	return max(concurrency-fastReservedSlots, 1)
}

// pool lazily makes the outbox's slots, Concurrency of them (at least
// one), and its long-running budget.
func (o *Outbox) pool() chan struct{} {
	o.poolOnce.Do(func() {
		n := max(o.Concurrency, 1)
		o.slots = make(chan struct{}, n)
		o.longRunning = &Limiter{Default: longRunningBudget(n)}
	})
	return o.slots
}

// Tick waits for a free slot (none while ctx lasts: it claims nothing),
// claims up to as many due actions as there are free slots, and starts
// each in its own slot; it returns how many it claimed without waiting
// for them. A slot is freed as soon as its action is recorded, so the
// next Tick claims behind it while slower actions are still in flight:
// at most Concurrency actions are, together. Wait waits for them.
func (o *Outbox) Tick(ctx, work context.Context) (int, error) {
	free := o.acquireSlots(ctx)
	if free == 0 {
		return 0, nil
	}
	claimed, err := o.Store.ClaimActionsExcept(ctx, o.Owner, free, o.LeaseTTL, o.skippedKinds())
	o.releaseSlots(free - len(claimed))
	if err != nil {
		return 0, err
	}
	for _, c := range claimed {
		kind := metrics.Bound(string(c.Action.Kind), metrics.ActionKinds)
		o.Metrics.ActionClaimLatency.WithLabelValues(kind).Observe(c.Waited.Seconds())
		o.inFlight.Go(func() {
			defer o.releaseSlots(1)
			o.Perform(work, c)
		})
	}
	return len(claimed), nil
}

// Wait returns once every action Tick started has been performed.
func (o *Outbox) Wait() { o.inFlight.Wait() }

// acquireSlots takes every free slot once at least one is: how many it
// took, 0 when ctx ended first.
func (o *Outbox) acquireSlots(ctx context.Context) int {
	slots := o.pool()
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return 0
	}
	n := 1
	for n < cap(slots) {
		select {
		case slots <- struct{}{}:
			n++
		default:
			return n
		}
	}
	return n
}

func (o *Outbox) releaseSlots(n int) {
	for range n {
		<-o.slots
	}
}

// skippedKinds are the kinds a claim leaves due: the long-running ones
// while their budget is full, so a free slot claims a quick write behind
// them instead of claiming and deferring each in turn. A batch may still
// claim more of them than the budget has left: Perform defers those.
func (o *Outbox) skippedKinds() []action.Kind {
	if o.longRunning.Full(longRunningKey) {
		return longRunningKinds
	}
	return nil
}

// acquireLongRunning takes a slot of the long-running budget for a
// long-running kind: false when the budget is full. A kind that is not
// long-running takes none and always gets true.
func (o *Outbox) acquireLongRunning(kind action.Kind) bool {
	if !isLongRunning(kind) {
		return true
	}
	o.pool()
	return o.longRunning.TryAcquire(longRunningKey)
}

// releaseLongRunning returns the slot acquireLongRunning took.
func (o *Outbox) releaseLongRunning(kind action.Kind) {
	if isLongRunning(kind) {
		o.longRunning.Release(longRunningKey)
	}
}
