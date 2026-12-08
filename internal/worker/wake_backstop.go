package worker

import (
	"context"
	"log/slog"
)

// MaxWakesPerPass bounds the pending wakes one backstop pass tries.
const MaxWakesPerPass = 200

// WakeStore tries the pending wakes (store.Store.FirePendingWakes).
type WakeStore interface {
	FirePendingWakes(ctx context.Context, limit int) (int, error)
}

// WakeBackstop tries up to MaxWakesPerPass pending wakes, least recently
// tried first, once per reconcile pass: the
// backstop of the writes that try a task's wake as they settle one of
// its subtasks (a settling write on a path that does not try it, or a
// try that failed after the write committed). A wake fires once
// whichever path fires it (store.fireWake).
type WakeBackstop struct {
	Store WakeStore
	Log   *slog.Logger
}

// Once tries the pending wakes.
func (w *WakeBackstop) Once(ctx context.Context) error {
	n, err := w.Store.FirePendingWakes(ctx, MaxWakesPerPass)
	if n > 0 {
		w.Log.Info("pending wakes fired by the backstop", "fired", n)
	}
	return err
}
