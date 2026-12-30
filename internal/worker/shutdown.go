package worker

import (
	"context"
	"time"
)

// handBackTimeout bounds the write that records the outcome of work cut
// by the end of the shutdown grace (GORDON_SHUTDOWN_GRACE): it must fit
// in the margin the pod's termination grace period leaves after it
// (Hollingsworth's terminationGraceMarginSeconds, 5 s).
const handBackTimeout = 3 * time.Second

// recordContext is the context an item's outcome is recorded with: ctx
// itself while it lasts, otherwise (its work cut by the shutdown) a
// context detached from it for handBackTimeout, so the row is handed
// back to the other replicas at once instead of staying leased until
// its lease expires (GORDON_LEASE_TTL).
func recordContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx.Err() == nil {
		return ctx, func() {}
	}
	return context.WithTimeout(context.WithoutCancel(ctx), handBackTimeout)
}
