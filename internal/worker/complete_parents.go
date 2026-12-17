package worker

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// MaxCompleteParents bounds the parents one sweep pass queues.
const MaxCompleteParents = 500

// CompleteParentsKey names the sweep's decisions (event.Synthetic's
// Reconcile): with the task, it makes one delivery key per parent, so a
// parent is queued once whichever worker sweeps it, again or later.
const CompleteParentsKey = "complete-parents"

// CompleteParentsStore is what the sweep reads and queues (store.Store).
type CompleteParentsStore interface {
	CompleteParents(ctx context.Context, after int64, limit int) ([]store.CompleteParent, error)
	Enqueue(ctx context.Context, ds []store.Delivery) (int, error)
}

// CompleteParentsSweep queues one decision of every open parent whose
// subtasks were all closed before Gordon closed complete chains at every
// level: no subtask closing again would decide it. Its decision closes
// it, or leaves it open, as any parent's (route.Router's complete). The
// sweep pages through them by Gordon id, one page per reconciler pass,
// until a pass finds fewer parents than its bound, then runs no more: a
// subtask closing later requeues its parents itself.
type CompleteParentsSweep struct {
	Store  CompleteParentsStore
	Config profile.Config
	Log    *slog.Logger
	after  int64
	swept  bool
}

// Once queues the decisions of the complete parents, until swept.
func (w *CompleteParentsSweep) Once(ctx context.Context) error {
	if w.swept {
		return nil
	}
	parents, err := w.Store.CompleteParents(ctx, w.after, MaxCompleteParents)
	if err != nil {
		return err
	}
	var ds []store.Delivery
	for _, p := range parents {
		proj, ok := w.Config.ProjectNamed(p.Project)
		if !ok {
			continue
		}
		d, err := store.TaskUpdate(p.Task, proj.VikunjaID, event.Synthetic{Reconcile: CompleteParentsKey})
		if err != nil {
			return fmt.Errorf("complete parent %d: %w", p.Task, err)
		}
		ds = append(ds, d)
	}
	if len(ds) > 0 {
		n, err := w.Store.Enqueue(ctx, ds)
		if err != nil {
			return err
		}
		if n > 0 {
			w.Log.Info("complete parents queued", "queued", n)
		}
	}
	if len(parents) > 0 {
		w.after = parents[len(parents)-1].Task
	}
	w.swept = len(parents) < MaxCompleteParents
	return nil
}
