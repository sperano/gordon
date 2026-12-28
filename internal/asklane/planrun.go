package asklane

import (
	"context"
	"errors"
	"fmt"

	gevent "github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// A planning request whose project runs its plans in their own Kelos
// Task (Executor.PlanRuns) is handed to a plan run when its Session is
// busy: another turn under way or waiting in its journal, or another ask
// holding it past the attempt's wait. The hand-off (store.HandPlanToRun)
// marks the request handed and queues Gordon's plan-run command, whose
// decision dispatches the run; the ask is then done, and its request is
// never posted to the Session. Only a request never posted (waiting) is
// handed off: one marked planning may be in the Session's journal
// already (post marks it before it sends), and stays there.
//
// While a task's handed request is pending, the plan run has the task's
// conversation: the task's other asks are held (errPlanRunning) until its
// end settles the request.

// LimitPlanRun is the deferred_total limit label of an ask held back by
// its task's plan run.
const LimitPlanRun = "plan-run"

// PlanRunDetail is the detail of the notice saying a planning request
// was handed to a plan run.
const PlanRunDetail = "plan-run-handed"

// planRunKey ends the key of an ask's plan-run notice.
const planRunKey = "plan-run"

var (
	// errPlanHanded ends a planning request's ask handed to a plan run:
	// done, nothing posted.
	errPlanHanded = errors.New("planning request handed to a plan run")
	// errPlanRunning holds an ask while its task's plan run is pending.
	errPlanRunning = errors.New("the task's plan runs in its own Kelos Task")
)

// PlanRunStore is what the executor writes and reads of a planning
// request handed to a plan run (store.Store's).
type PlanRunStore interface {
	HandPlanToRun(ctx context.Context, c gevent.Command) (bool, error)
	PlanRunActive(ctx context.Context, task int64) (bool, error)
}

// planRunHold holds q, a task's ask that is no planning request, while
// its task's plan run is pending; a chat, and a planning request, are
// never held for it.
func (e *Executor) planRunHold(ctx context.Context, q ask) error {
	if q.plan != "" || q.global || q.spec.Chat {
		return nil
	}
	active, err := e.Store.PlanRunActive(ctx, q.spec.Task)
	switch {
	case err != nil:
		return fmt.Errorf("reading task %d's plan run: %w", q.spec.Task, err)
	case !active:
		return nil
	}
	return held(outcome.Deferred(errPlanRunning, LimitPlanRun, e.BusyDelay),
		"the task's plan runs in its own Kelos Task, which has the task's conversation; the ask follows once it ends.")
}

// handOff hands q, a planning request its Session holds back with busy,
// to a plan run when its project runs plans so (errPlanHanded, a notice
// in the thread saying so); busy otherwise, and for a request no longer
// waiting, which the Session keeps (or which is no longer pending: the
// next attempt finds it so).
func (e *Executor) handOff(ctx context.Context, q ask, busy error) error {
	if q.plan == "" || e.PlanRuns == nil || !e.PlanRuns(q.spec.Project) {
		return busy
	}
	handed, err := e.Store.HandPlanToRun(ctx, gevent.PlanRunCommand(q.spec.Task, q.plan, q.spec.Text))
	switch {
	case err != nil:
		return err
	case !handed:
		return busy
	}
	body := notice.PlainText(fmt.Sprintf("Session %s is busy: the plan runs in its own Kelos Task instead.",
		q.session))
	key := planRunNoticeKey(q)
	if err := e.Store.RecordKeyedEntry(ctx, e.holdEntry(q, key, PlanRunDetail, body)); err != nil {
		return fmt.Errorf("recording plan run notice: %w", err)
	}
	return errPlanHanded
}

// planRunNoticeKey is the key of q's plan-run notice: after its hold
// notices' (store.AskHoldKey), which it ends.
func planRunNoticeKey(q ask) string { return store.AskHoldKey(q.session, q.value) + planRunKey }
