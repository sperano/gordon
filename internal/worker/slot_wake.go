package worker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// MaxWaitingParents bounds the chain parents one wake-up requeues.
const MaxWaitingParents = 200

// SlotWakeStore is what the slot wake-ups read and queue (store.Store).
type SlotWakeStore interface {
	SlotUse(ctx context.Context, project string) (store.SlotUse, error)
	WaitingParents(ctx context.Context, project string, limit int) ([]int64, error)
	Enqueue(ctx context.Context, ds []store.Delivery) (int, error)
}

// SlotWake asks again for the decisions of the chain parents of a
// parallel project (profile.Project.ParallelSubtasks) that may wait for
// a concurrency slot: as soon as a run of the project finishes (Freed,
// the run observer's hook), and once per interval while the project has
// a free slot (Once, the backstop for a wake-up lost between the run's
// record and its requeue, a run whose Task vanished, or slots raised).
// Each requeue is keyed by what woke it, so a repeated wake-up queues
// nothing more; a parent that waits for nothing decides nothing new.
type SlotWake struct {
	Store    SlotWakeStore
	Config   profile.Config
	Interval time.Duration
	Now      func() time.Time
	Log      *slog.Logger
}

// Wake-up keys: a finished run's generation, or the backstop's interval.
const (
	slotFreedPrefix = "slot-freed/"
	slotWaitPrefix  = "slot-wait/"
)

// Freed requeues the waiting parents of the project of run r, which the
// observer recorded finished.
func (w *SlotWake) Freed(ctx context.Context, r store.ObservedRun) error {
	proj, ok := w.parallel(r.Project)
	if !ok {
		return nil
	}
	return w.wake(ctx, proj, fmt.Sprintf("%s%s/%d", slotFreedPrefix, r.Name, r.InboxID))
}

// Once requeues the waiting parents of every parallel project with a
// free slot.
func (w *SlotWake) Once(ctx context.Context) error {
	slot := w.Now().Truncate(w.Interval).Unix()
	for _, p := range w.Config.Projects {
		if !p.ParallelSubtasks {
			continue
		}
		use, err := w.Store.SlotUse(ctx, p.Name)
		if err != nil {
			return err
		}
		if use.Slots == 0 || use.Free() == 0 {
			continue // nothing waits for a slot, or none is free
		}
		if err := w.wake(ctx, p, fmt.Sprintf("%s%d", slotWaitPrefix, slot)); err != nil {
			return err
		}
	}
	return nil
}

// wake requeues the project's waiting parents, each under source.
func (w *SlotWake) wake(ctx context.Context, p profile.Project, source string) error {
	parents, err := w.Store.WaitingParents(ctx, p.Name, MaxWaitingParents)
	if err != nil || len(parents) == 0 {
		return err
	}
	ds := make([]store.Delivery, 0, len(parents))
	for _, id := range parents {
		d, err := store.TaskUpdate(id, p.VikunjaID, event.Synthetic{Requeue: fmt.Sprintf("%s/%d", source, id), Depth: 1})
		if err != nil {
			return err
		}
		ds = append(ds, d)
	}
	n, err := w.Store.Enqueue(ctx, ds)
	if err == nil && n > 0 {
		w.Log.Info("chain parents waiting for a slot requeued", "project", p.Name, "queued", n)
	}
	return err
}

func (w *SlotWake) parallel(name string) (profile.Project, bool) {
	for _, p := range w.Config.Projects {
		if p.Name == name && p.ParallelSubtasks {
			return p, true
		}
	}
	return profile.Project{}, false
}
