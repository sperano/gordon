package submit

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// RetractStore is the part of the store a retraction uses.
type RetractStore interface {
	RunToSubmit(ctx context.Context, name string) (store.SubmitRun, error)
	CancelRuns(ctx context.Context, names []string) ([]string, error)
	WithAdmission(ctx context.Context, fn func(context.Context) error) error
	TaskResponders(ctx context.Context, task int64, except string) ([]store.Responder, error)
	SettleTaskStatus(ctx context.Context, inboxID int64, c route.StatusChange,
		busy func(context.Context, []store.Responder) (bool, error)) error
}

// Retractor takes back a Vikunja task's queued messages
// (action.RetractRun): holding the admission lock, so no submission is
// between its check and its create, it finishes each named run still
// waiting for its Task, which is then never created. A run whose Task
// exists, recorded or not yet (created under the lock a moment ago), has
// started: it is left alone, and nothing is deleted. Once the lock is
// released, a task left with no unfinished run answering it moves from
// running to waiting_on_you: decided from what the retraction left, not
// from the router's earlier view.
type Retractor struct {
	Store RetractStore
	Kelos TaskAPI
}

// Execute retracts the runs the action names that have not started,
// then settles the task's status. The settle reads Kelos for each
// finished responder, so it runs after the admission lock is released,
// never stalling other submissions; it needs no lock but the task's row
// (idle): a run admitted meanwhile is unfinished in the store, which
// keeps the task running.
func (r *Retractor) Execute(ctx context.Context, a action.Action) error {
	task, names, err := retracted(a)
	if err != nil {
		return err
	}
	var inbox int64
	err = r.Store.WithAdmission(ctx, func(ctx context.Context) error {
		inbox, err = r.retract(ctx, names)
		return err
	})
	if err != nil {
		return err
	}
	return r.idle(ctx, task, inbox)
}

// retract finishes each of names still waiting for its Task, and returns
// a named run's generation (0 when Gordon knows none of them).
func (r *Retractor) retract(ctx context.Context, names []string) (int64, error) {
	var queued []string
	inbox := int64(0)
	for _, name := range names {
		run, ok, err := r.unstarted(ctx, name)
		if err != nil {
			return 0, err
		}
		if run.InboxID != 0 {
			inbox = run.InboxID
		}
		if ok {
			queued = append(queued, name)
		}
	}
	if len(queued) > 0 {
		if _, err := r.Store.CancelRuns(ctx, queued); err != nil {
			return 0, err
		}
	}
	return inbox, nil
}

// settleAttempts bounds how often idle reads the finished responders'
// Tasks again when the locked read finds one it did not read; past it,
// the action is retried.
const settleAttempts = 3

// errUnchecked reports a finished responder the locked read returns
// whose Task was not read before the lock was taken.
var errUnchecked = errors.New("a responder finished after its Task was read")

// idle moves task from running to waiting_on_you when no run answers it
// any longer; inbox is a retracted run's generation, which the status
// projection is queued on (0, no run the action names is known: nothing
// moves). The check and the write share one transaction on the task's
// locked row, so a follow-up a decision records meanwhile keeps it
// running. Kelos is read before that transaction, never holding the row
// lock: a responder that finished in between is read on the next
// attempt.
func (r *Retractor) idle(ctx context.Context, task, inbox int64) error {
	if inbox == 0 {
		return nil
	}
	c := route.StatusChange{TaskID: task, Status: route.StatusWaitingOnYou, From: []string{route.StatusRunning}}
	for range settleAttempts {
		live, err := r.liveTasks(ctx, task)
		if err != nil {
			return err
		}
		err = r.Store.SettleTaskStatus(ctx, inbox, c, func(_ context.Context, others []store.Responder) (bool, error) {
			return answering(others, live)
		})
		if !errors.Is(err, errUnchecked) {
			return err
		}
	}
	return fmt.Errorf("settle task %d: %w", task, errUnchecked)
}

// liveTasks reads, for each finished responder of task, whether Kelos
// still runs its Task (a cancelled run whose Task is still being
// deleted), which holds the task's next message too (answeredFirst). A
// task with an unfinished responder is answered whatever they report:
// none is read.
func (r *Retractor) liveTasks(ctx context.Context, task int64) (map[string]bool, error) {
	others, err := r.Store.TaskResponders(ctx, task, "")
	if err != nil {
		return nil, err
	}
	live := make(map[string]bool, len(others))
	for _, o := range others {
		if !o.Finished {
			return nil, nil
		}
		t, _, err := r.Kelos.Get(ctx, o.Name)
		switch {
		case kelos.IsNotFound(err):
			live[o.Name] = false
		case err != nil:
			return nil, refusedPermanent(err)
		default:
			live[o.Name] = !t.Finished()
		}
	}
	return live, nil
}

// answering reports a responder still answering its task: one Gordon
// has not finished, whatever the others report, or one finished whose
// Task live reports running. A finished responder live has no entry for
// was read unfinished, or not at all: errUnchecked.
func answering(others []store.Responder, live map[string]bool) (bool, error) {
	if slices.ContainsFunc(others, func(o store.Responder) bool { return !o.Finished }) {
		return true, nil
	}
	for _, o := range others {
		running, read := live[o.Name]
		switch {
		case !read:
			return false, errUnchecked
		case running:
			return true, nil
		}
	}
	return false, nil
}

// Recover retracts again: retracting is idempotent (a run finished stays
// finished, one started is left alone), so it is applied once it ran.
func (r *Retractor) Recover(ctx context.Context, a action.Action) (bool, error) {
	if err := r.Execute(ctx, a); err != nil {
		return false, err
	}
	return true, nil
}

// unstarted reads the run and reports it still submitting with no Task
// of its name in Kelos; a run Gordon does not know is the zero run.
func (r *Retractor) unstarted(ctx context.Context, name string) (store.SubmitRun, bool, error) {
	run, err := r.Store.RunToSubmit(ctx, name)
	switch {
	case errors.Is(err, store.ErrNoRun):
		return store.SubmitRun{}, false, nil
	case err != nil:
		return run, false, err
	case run.Submitted():
		return run, false, nil
	}
	_, _, err = r.Kelos.Get(ctx, name)
	switch {
	case kelos.IsNotFound(err):
		return run, true, nil
	case err != nil:
		return run, false, refusedPermanent(err)
	}
	return run, false, nil
}

// retracted is the Vikunja task and the run names a retraction's action
// names.
func retracted(a action.Action) (int64, []string, error) {
	id, ok := strings.CutPrefix(string(a.Target), action.TaskPrefix)
	task, err := strconv.ParseInt(id, 10, 64)
	if a.Kind != action.RetractRun || !ok || err != nil || task <= 0 || a.Detail == "" {
		return 0, nil, worker.Permanent(fmt.Errorf("malformed retraction: %s %s", a.Kind, a.Target))
	}
	return task, strings.Split(a.Detail, ","), nil
}
