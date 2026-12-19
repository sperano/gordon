package worker

import (
	"context"
)

// Pump claims as many due actions as Concurrency has slots free and
// starts performing each on work, without waiting for them: an action
// that takes long (an ask's or the global chat's turn, which lasts as
// long as its agent works) holds its own slot only, never the actions
// queued after it, among them the writes that very turn queues. With no
// slot free it first waits for one, or for ctx's end (then it claims
// nothing). It returns how many actions it claimed.
func (o *Outbox) Pump(ctx, work context.Context) (int, error) {
	free := o.acquire(ctx)
	if free == 0 {
		return 0, nil
	}
	claimed, err := o.Store.ClaimActions(ctx, o.Owner, free, o.LeaseTTL)
	o.release(free - len(claimed))
	if err != nil {
		return 0, err
	}
	for _, c := range claimed {
		o.inflight.Go(func() {
			defer o.release(1)
			o.Perform(work, c)
		})
	}
	return len(claimed), nil
}

// Wait returns once every action Pump started has returned.
func (o *Outbox) Wait() { o.inflight.Wait() }

// acquire takes one free slot, waiting for it until ctx ends, then every
// other slot free; it returns how many it took (0 once ctx ended).
func (o *Outbox) acquire(ctx context.Context) int {
	o.slotsOnce.Do(func() { o.slots = make(chan struct{}, max(o.Concurrency, 1)) })
	if ctx.Err() != nil {
		return 0
	}
	select {
	case o.slots <- struct{}{}:
	case <-ctx.Done():
		return 0
	}
	n := 1
	for n < cap(o.slots) {
		select {
		case o.slots <- struct{}{}:
			n++
		default:
			return n
		}
	}
	return n
}

// release frees n slots.
func (o *Outbox) release(n int) {
	for range n {
		<-o.slots
	}
}
