package submit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// setStatus gives the task's row status, creating the row when missing.
func (e *env) setStatus(t *testing.T, task int64, status string) {
	t.Helper()
	storetest.Exec(t, e.dbURL, `INSERT INTO tasks (id, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES ($1, 'gordon', 'Ship it', $2, 'do')
		ON CONFLICT (id) DO UPDATE SET status = excluded.status`, task, status)
}

func (e *env) status(t *testing.T, task int64) string {
	t.Helper()
	var status string
	storetest.QueryRow(t, e.dbURL, `SELECT status FROM tasks WHERE id = $1`, []any{task}, &status)
	return status
}

func retractOf(task string, runs ...string) action.Action {
	a := action.New(action.RetractRun, action.Target(action.TaskPrefix+task), "")
	a.Detail = strings.Join(runs, ",")
	return a
}

// TestRetractedMessageIsNeverAnswered: a follow-up queued behind the
// task's live run is finished and its submission cancelled; the live run
// is left running, and the follow-up is not created once it ends.
func TestRetractedMessageIsNeverAnswered(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	impl := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	fu := e.followUp(t, impl, implementID, 9001)
	e.perform(t)
	e.setStatus(t, implementID, "running")
	r := &Retractor{Store: e.store, Kelos: e.api}
	if err := r.Execute(ctx, retractOf("1624", fu, "vik-1624-gordon-followup-cmt404")); err != nil {
		t.Fatal(err)
	}
	if got := e.status(t, implementID); got != "running" {
		t.Fatalf("status %q with the live run left, want running", got)
	}
	if st, _, msg := e.action(t, fu); st != store.ActionDone || msg != "cancelled: run stopped" {
		t.Fatalf("submission %s %q, want done, cancelled", st, msg)
	}
	if st, _ := e.run(t, fu); st != "finished" {
		t.Fatalf("retracted run %s, want finished", st)
	}
	if st, exists := e.run(t, impl); st != "active" || !exists {
		t.Fatalf("live run %s exists %v, want left running", st, exists)
	}
	e.kelos.SetPhase(impl, kelos.PhaseSucceeded)
	e.due(t)
	e.perform(t)
	if !slices.Equal(e.created(), []string{impl}) {
		t.Fatalf("created %v, want only the implementation", e.created())
	}
}

// TestRetractLeavesStartedRuns: a run whose Task was created (recorded,
// or created under the lock and not recorded yet) has started; the
// retraction leaves both, applied.
func TestRetractLeavesStartedRuns(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	impl := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	unrecorded := e.followUp(t, impl, implementID, 9001)
	e.kelos.Put(running(unrecorded, "claude-opus", "gordon", "", kelos.PhaseRunning))
	r := &Retractor{Store: e.store, Kelos: e.api}
	a := retractOf("1624", impl, unrecorded)
	applied, err := r.Recover(ctx, a)
	if err != nil || !applied {
		t.Fatalf("Recover = %v, %v; want applied", applied, err)
	}
	if st, _ := e.run(t, unrecorded); st != "submitting" {
		t.Fatalf("created run %s, want left submitting", st)
	}
	if st, _ := e.run(t, impl); st != "active" {
		t.Fatalf("started run %s, want active", st)
	}
	if st, _, _ := e.action(t, unrecorded); st != store.ActionPending {
		t.Fatalf("its submission %s, want left pending", st)
	}
}

// TestRetractOfTheLastMessageIdlesTheTask: retracting the only unfinished
// run of the task moves its status from running to waiting_on_you, with
// the status projection queued on the retracted run's generation, also
// when the finished run's Task is gone. A task in another status stays,
// and so does one whose named follow-up started meanwhile (its Task
// created under the lock, not recorded yet), or whose finished run's Task
// Kelos still runs (cancelled, not deleted yet): the retraction decides
// from what it left, not from the router's view.
func TestRetractOfTheLastMessageIdlesTheTask(t *testing.T) {
	for _, c := range []struct {
		name, from, want string
		started          bool
		phase            string // the finished run's Task's phase; "" for deleted
	}{
		{"running", "running", "waiting_on_you", false, kelos.PhaseSucceeded},
		{"finished Task gone", "running", "waiting_on_you", false, ""},
		{"review", "review", "review", false, kelos.PhaseSucceeded},
		{"started meanwhile", "running", "running", true, kelos.PhaseSucceeded},
		{"cancelled Task still running", "running", "running", false, kelos.PhaseRunning},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, dispatch.Limits{})
			impl := e.implement(t, implementID, "claude-opus")
			e.perform(t)
			if c.phase == "" {
				e.kelos.Delete(impl)
			} else {
				e.kelos.SetPhase(impl, c.phase)
			}
			storetest.Exec(t, e.dbURL, `UPDATE runs SET state = 'finished' WHERE name = $1`, impl)
			fu := e.followUp(t, impl, implementID, 9001)
			if c.started {
				e.kelos.Put(running(fu, "claude-opus", "gordon", "", kelos.PhaseRunning))
			}
			e.setStatus(t, implementID, c.from)
			r := &Retractor{Store: e.store, Kelos: e.api}
			if err := r.Execute(ctx, retractOf("1624", fu)); err != nil {
				t.Fatal(err)
			}
			if got := e.status(t, implementID); got != c.want {
				t.Fatalf("status %q, want %q", got, c.want)
			}
		})
	}
}

// getFails is a Kelos API whose Get of name fails with err.
type getFails struct {
	TaskAPI
	name string
	err  error
}

func (g getFails) Get(ctx context.Context, name string) (kelos.Task, json.RawMessage, error) {
	if name == g.name {
		return kelos.Task{}, nil, g.err
	}
	return g.TaskAPI.Get(ctx, name)
}

// TestRetractIdleCheckFailure: when the finished run's Task cannot be
// read, the status stays and the error is returned: a refused read is
// permanent, any other is retried.
func TestRetractIdleCheckFailure(t *testing.T) {
	for _, c := range []struct {
		name      string
		err       error
		permanent bool
	}{
		{"refused", &kelos.Error{Status: http.StatusForbidden}, true},
		{"unavailable", &kelos.Error{Status: http.StatusServiceUnavailable}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, dispatch.Limits{})
			impl := e.implement(t, implementID, "claude-opus")
			e.perform(t)
			storetest.Exec(t, e.dbURL, `UPDATE runs SET state = 'finished' WHERE name = $1`, impl)
			fu := e.followUp(t, impl, implementID, 9001)
			e.setStatus(t, implementID, "running")
			r := &Retractor{Store: e.store, Kelos: getFails{TaskAPI: e.api, name: impl, err: c.err}}
			err := r.Execute(ctx, retractOf("1624", fu))
			if !errors.Is(err, c.err) || outcome.IsPermanent(err) != c.permanent {
				t.Fatalf("Execute = %v, want %v, permanent %v", err, c.err, c.permanent)
			}
			if got := e.status(t, implementID); got != "running" {
				t.Fatalf("status %q, want running", got)
			}
		})
	}
}

// TestRetractIdleCheckSkipsFinishedTasksBehindAnUnfinishedRun: with a
// run still unfinished, the task stays running and no finished
// responder's Task is read: one whose read is refused fails nothing.
func TestRetractIdleCheckSkipsFinishedTasksBehindAnUnfinishedRun(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	impl := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	done := e.followUp(t, impl, implementID, 9000)
	storetest.Exec(t, e.dbURL, `UPDATE runs SET state = 'finished', task_exists = true WHERE name = $1`, done)
	fu := e.followUp(t, impl, implementID, 9001)
	e.setStatus(t, implementID, "running")
	refused := &kelos.Error{Status: http.StatusForbidden}
	r := &Retractor{Store: e.store, Kelos: getFails{TaskAPI: e.api, name: done, err: refused}}
	if err := r.Execute(ctx, retractOf("1624", fu)); err != nil {
		t.Fatalf("Execute = %v, want nil", err)
	}
	if got := e.status(t, implementID); got != "running" {
		t.Fatalf("status %q, want running", got)
	}
}

func TestRetractRefusesOtherTargets(t *testing.T) {
	r := &Retractor{}
	for _, a := range []action.Action{
		retractOf("", "x"),
		retractOf("5/6", "x"),
		retractOf("x", "y"),
		retractOf("0", "y"),
		retractOf("5"),
		{Kind: action.CancelRun, Target: action.Task(5), Detail: "x"},
	} {
		if err := r.Execute(ctx, a); !outcome.IsPermanent(err) {
			t.Errorf("Execute(%s %s %q) = %v, want permanent", a.Kind, a.Target, a.Detail, err)
		}
	}
	// The text differs from the previous release's "not a retraction", which
	// the task_provider migration's trigger refuses to dead-letter.
	want := "permanent: malformed retraction: retract-run task/5"
	if err := r.Execute(ctx, retractOf("5")); err == nil || err.Error() != want {
		t.Errorf("no runs: %v, want %q", err, want)
	}
}

// lockWatch is the store, recording whether SettleTaskStatus or
// WithAdmission is under way; staleReads TaskResponders reads before it
// returns no responder, as if each finished after it.
type lockWatch struct {
	*store.Store
	locked     bool
	admitted   bool
	staleReads int
	settles    int
}

func (l *lockWatch) WithAdmission(ctx context.Context, fn func(context.Context) error) error {
	return l.Store.WithAdmission(ctx, func(ctx context.Context) error {
		l.admitted = true
		defer func() { l.admitted = false }()
		return fn(ctx)
	})
}

func (l *lockWatch) TaskResponders(ctx context.Context, task int64, except string) ([]store.Responder, error) {
	if l.staleReads > 0 {
		l.staleReads--
		return nil, nil
	}
	return l.Store.TaskResponders(ctx, task, except)
}

func (l *lockWatch) SettleTaskStatus(ctx context.Context, inboxID int64, c route.StatusChange,
	busy func(context.Context, []store.Responder) (bool, error)) error {
	l.locked = true
	defer func() { l.locked = false }()
	l.settles++
	return l.Store.SettleTaskStatus(ctx, inboxID, c, busy)
}

// getWatch is a Kelos API counting the Gets made while watch holds the
// task's row lock, and those of a Task other than the retracted run's
// made holding the admission lock.
type getWatch struct {
	TaskAPI
	watch     *lockWatch
	retracted string
	locked    *int
	admitted  *int
}

func (g getWatch) Get(ctx context.Context, name string) (kelos.Task, json.RawMessage, error) {
	if g.watch.locked {
		*g.locked++
	}
	if g.watch.admitted && name != g.retracted {
		*g.admitted++
	}
	return g.TaskAPI.Get(ctx, name)
}

// TestRetractIdleCheckReadsKelosOutsideTheRowLock: the finished run's
// Task is read before the task's row is locked, never holding it nor the
// admission lock; a
// responder the locked read finds that was not read before is read
// again on the next attempt, and past settleAttempts the status stays and
// the retryable errUnchecked is returned.
func TestRetractIdleCheckReadsKelosOutsideTheRowLock(t *testing.T) {
	for _, c := range []struct {
		name          string
		staleReads    int
		want          string
		wantSettles   int
		wantUnchecked bool
	}{
		{"read before the lock", 0, "waiting_on_you", 1, false},
		{"finished meanwhile", 1, "waiting_on_you", 2, false},
		{"finished meanwhile every attempt", settleAttempts, "running", settleAttempts, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, dispatch.Limits{})
			impl := e.implement(t, implementID, "claude-opus")
			e.perform(t)
			e.kelos.SetPhase(impl, kelos.PhaseSucceeded)
			storetest.Exec(t, e.dbURL, `UPDATE runs SET state = 'finished' WHERE name = $1`, impl)
			fu := e.followUp(t, impl, implementID, 9001)
			e.setStatus(t, implementID, "running")
			watch := &lockWatch{Store: e.store, staleReads: c.staleReads}
			var lockedGets, admittedGets int
			r := &Retractor{Store: watch, Kelos: getWatch{TaskAPI: e.api, watch: watch, retracted: fu,
				locked: &lockedGets, admitted: &admittedGets}}
			err := r.Execute(ctx, retractOf("1624", fu))
			switch {
			case c.wantUnchecked && (!errors.Is(err, errUnchecked) || outcome.IsPermanent(err)):
				t.Fatalf("Execute = %v, want the retryable errUnchecked", err)
			case !c.wantUnchecked && err != nil:
				t.Fatalf("Execute = %v, want nil", err)
			}
			if lockedGets != 0 {
				t.Fatalf("%d Kelos reads holding the task's row lock, want 0", lockedGets)
			}
			if admittedGets != 0 {
				t.Fatalf("%d responder Task reads holding the admission lock, want 0", admittedGets)
			}
			if watch.settles != c.wantSettles {
				t.Fatalf("%d settle attempts, want %d", watch.settles, c.wantSettles)
			}
			if got := e.status(t, implementID); got != c.want {
				t.Fatalf("status %q, want %q", got, c.want)
			}
		})
	}
}

// TestRetractOfUnknownRunsMovesNothing: runs Gordon does not know are
// no generation to settle on: the task's status stays.
func TestRetractOfUnknownRunsMovesNothing(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	e.setStatus(t, implementID, "running")
	r := &Retractor{Store: e.store, Kelos: e.api}
	if err := r.Execute(ctx, retractOf("1624", "vik-1624-gordon-followup-unknown")); err != nil {
		t.Fatal(err)
	}
	if got := e.status(t, implementID); got != "running" {
		t.Fatalf("status %q, want running", got)
	}
}

// TestRetractUnstartedCheckFailure: when a queued run's Task cannot be
// looked up, the run is not finished and the error is returned,
// permanent for a refusal; Recover reports the retraction not applied.
func TestRetractUnstartedCheckFailure(t *testing.T) {
	for _, f := range kelosFailures {
		t.Run(f.name, func(t *testing.T) {
			e := newEnv(t, dispatch.Limits{})
			impl := e.implement(t, implementID, "claude-opus")
			e.perform(t)
			fu := e.followUp(t, impl, implementID, 9001)
			e.setStatus(t, implementID, "running")
			r := &Retractor{Store: e.store, Kelos: getFails{TaskAPI: e.api, name: fu, err: f.err}}
			if err := r.Execute(ctx, retractOf("1624", fu)); !errors.Is(err, f.err) || outcome.IsPermanent(err) != f.permanent {
				t.Fatalf("Execute = %v, want %v, permanent %v", err, f.err, f.permanent)
			}
			if applied, err := r.Recover(ctx, retractOf("1624", fu)); applied || !errors.Is(err, f.err) {
				t.Fatalf("Recover = %v, %v; want not applied, %v", applied, err, f.err)
			}
			if st, _ := e.run(t, fu); st != "submitting" {
				t.Fatalf("run %s, want still submitting", st)
			}
		})
	}
}
