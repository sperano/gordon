package lifecycle

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// labelLockPrefix names the lock a label's lookup and creation hold, so
// two projections of one status never create its label twice.
const labelLockPrefix = "vikunja/label/"

// projectionLockPrefix names the lock a task's projection holds from its
// status check to its last write, so two projections of one task never
// interleave and leave the older status on the card.
const projectionLockPrefix = "vikunja/projection/"

// TaskRows reads the task row whose status a projection writes: alone
// for the check before the write, and on the projection lock's own
// transaction under it, so a projection never holds two pool connections.
type TaskRows interface {
	TaskByKey(ctx context.Context, vikunjaID int64) (int64, store.TaskRow, error)
	WithTaskStatus(ctx context.Context, target string, vikunjaID int64,
		fn func(context.Context, store.TaskStatus) error) error
}

// labelsView is the part of t a projection reads: its label titles.
func labelsView(t Task) event.Task {
	v := event.Task{ID: t.ID, ProjectID: t.ProjectID, Done: t.Done}
	for _, l := range t.Labels {
		v.Labels = append(v.Labels, l.Title)
	}
	return v
}

// projectApplied reports a projection with nothing left to write: the
// task row's status is no longer the action's (the decision that changed
// it projects the new one, so an older action never overwrites a newer
// status), or the task shows the status label alone.
func (e *Executor) projectApplied(ctx context.Context, a action.Action) (bool, error) {
	id, err := taskTarget(a)
	if err != nil {
		return false, err
	}
	_, row, err := e.Tasks.TaskByKey(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading the task row: %w", err)
	}
	_, done, err := e.projectionState(ctx, id, a.Value, row.Status)
	return done, err
}

// rowStatus is the status of the Vikunja task's row, "" when it has none.
func (e *Executor) rowStatus(ctx context.Context, id int64) (store.TaskStatus, error) {
	_, row, err := e.Tasks.TaskByKey(ctx, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("reading the task row: %w", err)
	}
	return row.Status, nil
}

// projectionState is the fresh task and whether its projection of
// status has nothing left to write, given the task row's status (""
// when it has no row, which has nothing to project). The row decides
// first: a superseded action reads nothing from Vikunja.
func (e *Executor) projectionState(ctx context.Context, id int64, status string, row store.TaskStatus) (Task, bool, error) {
	if string(row) != status {
		return Task{}, true, nil
	}
	if only, err := e.gordonOnly(ctx, id); err != nil || only {
		// Gordon's status is a Gordon-only task's card: nothing to project.
		return Task{}, only, err
	}
	t, err := e.task(ctx, id)
	if err != nil {
		return Task{}, false, err
	}
	return t, route.Projected(labelsView(t), status), nil
}

// project resolves the status label first, creating it under its own
// lock, so a projection never holds two target locks (two pool
// connections) at once; then it checks again under the task's
// projection lock, against the row read on that lock's transaction,
// takes every other status label off the task and puts the action's on.
func (e *Executor) project(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	want := route.StatusLabel(a.Value)
	label, err := e.statusLabelID(ctx, want)
	if err != nil {
		return err
	}
	return e.Tasks.WithTaskStatus(ctx, projectionLockPrefix+string(a.Target), id, func(ctx context.Context, row store.TaskStatus) error {
		t, done, err := e.projectionState(ctx, id, a.Value, row)
		if err != nil || done {
			return err
		}
		return e.replaceStatusLabel(ctx, id, t, want, label)
	})
}

// replaceStatusLabel takes every status label but want off t (task id),
// then puts want (label id) on.
func (e *Executor) replaceStatusLabel(ctx context.Context, id int64, t Task, want string, label int64) error {
	has := false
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
