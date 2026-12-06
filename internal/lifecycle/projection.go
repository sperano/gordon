package lifecycle

import (
	"context"
	"fmt"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// labelLockPrefix names the lock a label's lookup and creation hold, so
// two projections of one status never create its label twice.
const labelLockPrefix = "vikunja/label/"

// statusView is the part of t the status derivation reads: label and
// bucket titles, done, and the tasks blocking it.
func statusView(t Task) event.Task {
	v := event.Task{ID: t.ID, ProjectID: t.ProjectID, Done: t.Done}
	for _, l := range t.Labels {
		v.Labels = append(v.Labels, l.Title)
	}
	for _, b := range t.Buckets {
		v.Buckets = append(v.Buckets, b.Title)
	}
	for _, b := range t.RelatedTasks[relationBlocked] {
		v.Relations.BlockedBy = append(v.Relations.BlockedBy, event.Related{ID: b.ID, Done: b.Done})
	}
	return v
}

// projectApplied reports a projection with nothing left to write: the
// task shows the status label alone, or its status is no longer the
// action's (the decision of the change that moved it projects the new
// one, so an older action never overwrites a newer status).
func (e *Executor) projectApplied(ctx context.Context, a action.Action) (bool, error) {
	id, err := taskTarget(a)
	if err != nil {
		return false, err
	}
	t, err := e.W.Task(ctx, id)
	if err != nil {
		return false, err
	}
	v := statusView(t)
	return route.TaskStatus(e.Policy, v) != a.Value || route.Projected(v, a.Value), nil
}

// project takes every other status label off the task, then puts the
// action's on, creating the label when Gordon's user sees none of that
// title.
func (e *Executor) project(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	t, err := e.W.Task(ctx, id)
	if err != nil {
		return err
	}
	want, has := route.StatusLabel(a.Value), false
	for _, l := range t.Labels {
		switch {
		case l.Title == want:
			has = true
		case route.IsStatusLabel(l.Title):
			if err := e.W.RemoveLabel(ctx, id, l.ID); err != nil {
				return err
			}
		}
	}
	if has {
		return nil
	}
	label, err := e.statusLabelID(ctx, want)
	if err != nil {
		return err
	}
	return e.W.AddLabel(ctx, id, label)
}

// statusLabelID is the id of the label titled title, created under the
// label's lock when Gordon's user sees none.
func (e *Executor) statusLabelID(ctx context.Context, title string) (int64, error) {
	if id, ok, err := e.W.LabelID(ctx, title); err != nil || ok {
		return id, err
	}
	var id int64
	err := e.Lock.WithTargetLock(ctx, labelLockPrefix+title, func(ctx context.Context) error {
		found, ok, err := e.W.LabelID(ctx, title)
		if err != nil || ok {
			id = found
			return err
		}
		l, err := e.W.CreateLabel(ctx, title)
		if err != nil {
			return fmt.Errorf("creating label %q: %w", title, err)
		}
		id = l.ID
		return nil
	})
	return id, err
}
