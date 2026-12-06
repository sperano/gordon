package worker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// MaxStepsWaitTasks bounds the tasks one steps-wait pass looks at.
const MaxStepsWaitTasks = 200

// StepsWaitStore is what the steps-wait pass reads and queues
// (store.Store).
type StepsWaitStore interface {
	PendingStepTasks(ctx context.Context, limit int) ([]store.StepTask, error)
	TaskSteps(ctx context.Context, task int64) (route.Steps, error)
	Enqueue(ctx context.Context, ds []store.Delivery) (int, error)
}

// StepsWait asks again for the decision of every open task whose next
// post-merge step waits for an ArgoCD Application to sync its merge
// commit, once the Application has: no webhook says when it does. It
// queues at most one decision per task and interval, and logs a sync it
// cannot read (the decision would only wait on it).
type StepsWait struct {
	Store    StepsWaitStore
	Syncs    SyncReader
	Config   profile.Config
	Interval time.Duration
	Now      func() time.Time
	Log      *slog.Logger
}

// stepsWaitPrefix starts a steps-wait requeue: one per task and interval.
const stepsWaitPrefix = "steps-wait/"

// Once queues the decisions of the tasks waiting for a sync.
func (w *StepsWait) Once(ctx context.Context) error {
	tasks, err := w.Store.PendingStepTasks(ctx, MaxStepsWaitTasks)
	if err != nil {
		return err
	}
	slot := w.Now().Truncate(w.Interval).Unix()
	var ds []store.Delivery
	for _, t := range tasks {
		d, ok, err := w.delivery(ctx, t, slot)
		if err != nil {
			return err
		}
		if ok {
			ds = append(ds, d)
		}
	}
	if len(ds) == 0 {
		return nil
	}
	n, err := w.Store.Enqueue(ctx, ds)
	if err == nil && n > 0 {
		w.Log.Info("steps waiting for ArgoCD requeued", "queued", n)
	}
	return err
}

// delivery is the requeue of a task whose next step waited for a sync
// that happened, false for any other.
func (w *StepsWait) delivery(ctx context.Context, t store.StepTask, slot int64) (store.Delivery, bool, error) {
	proj, ok := w.project(t.Project)
	if !ok || w.Syncs == nil {
		return store.Delivery{}, false, nil
	}
	steps, err := w.Store.TaskSteps(ctx, t.Task)
	app := steps.WaitsForSync()
	if err != nil || app == "" {
		return store.Delivery{}, false, err
	}
	synced, err := w.Syncs.Synced(ctx, app, steps.Merge.Repository, steps.Merge.SHA)
	if err != nil {
		w.Log.Warn("post-merge step's ArgoCD sync unreadable", "task", t.Task, "application", app, "error", err)
		return store.Delivery{}, false, nil
	}
	if !synced {
		return store.Delivery{}, false, nil
	}
	d, err := store.TaskUpdate(t.Task, proj.VikunjaID,
		event.Synthetic{Requeue: fmt.Sprintf("%s%d/%d", stepsWaitPrefix, t.Task, slot)})
	return d, err == nil, err
}

func (w *StepsWait) project(name string) (profile.Project, bool) {
	for _, p := range w.Config.Projects {
		if p.Name == name {
			return p, true
		}
	}
	return profile.Project{}, false
}
