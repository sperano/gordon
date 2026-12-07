package submit

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// RetractStore is the part of the store a retraction uses.
type RetractStore interface {
	RunToSubmit(ctx context.Context, name string) (store.SubmitRun, error)
	CancelRuns(ctx context.Context, names []string) ([]string, error)
	WithAdmission(ctx context.Context, fn func(context.Context) error) error
}

// Retractor takes back a Vikunja task's queued messages
// (action.RetractRun): holding the admission lock, so no submission is
// between its check and its create, it finishes each named run still
// waiting for its Task, which is then never created. A run whose Task
// exists, recorded or not yet (created under the lock a moment ago), has
// started: it is left alone, and nothing is deleted.
type Retractor struct {
	Store RetractStore
	Kelos TaskAPI
}

// Execute retracts the runs the action names that have not started.
func (r *Retractor) Execute(ctx context.Context, a action.Action) error {
	names, err := retracted(a)
	if err != nil {
		return err
	}
	return r.Store.WithAdmission(ctx, func(ctx context.Context) error {
		var queued []string
		for _, name := range names {
			ok, err := r.unstarted(ctx, name)
			if err != nil {
				return err
			}
			if ok {
				queued = append(queued, name)
			}
		}
		if len(queued) == 0 {
			return nil
		}
		_, err := r.Store.CancelRuns(ctx, queued)
		return err
	})
}

// Recover retracts again: retracting is idempotent (a run finished stays
// finished, one started is left alone), so it is applied once it ran.
func (r *Retractor) Recover(ctx context.Context, a action.Action) (bool, error) {
	if err := r.Execute(ctx, a); err != nil {
		return false, err
	}
	return true, nil
}

// unstarted reports a run still submitting with no Task of its name in
// Kelos.
func (r *Retractor) unstarted(ctx context.Context, name string) (bool, error) {
	run, err := r.Store.RunToSubmit(ctx, name)
	switch {
	case errors.Is(err, store.ErrNoRun):
		return false, nil
	case err != nil:
		return false, err
	case run.Submitted():
		return false, nil
	}
	_, _, err = r.Kelos.Get(ctx, name)
	switch {
	case kelos.IsNotFound(err):
		return true, nil
	case err != nil:
		return false, refusedPermanent(err)
	}
	return false, nil
}

// retracted is the run names a retraction's action names.
func retracted(a action.Action) ([]string, error) {
	id, ok := strings.CutPrefix(string(a.Target), vikunjaTaskPrefix)
	if a.Kind != action.RetractRun || !ok || id == "" || strings.Contains(id, "/") || a.Detail == "" {
		return nil, worker.Permanent(fmt.Errorf("not a retraction: %s %s", a.Kind, a.Target))
	}
	return strings.Split(a.Detail, ","), nil
}
