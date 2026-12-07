package submit

import (
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

func retractOf(task string, runs ...string) action.Action {
	a := action.New(action.RetractRun, action.Target(vikunjaTaskPrefix+task), "")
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
	r := &Retractor{Store: e.store, Kelos: e.api}
	if err := r.Execute(ctx, retractOf("1624", fu, "vik-1624-gordon-followup-cmt404")); err != nil {
		t.Fatal(err)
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

func TestRetractRefusesOtherTargets(t *testing.T) {
	r := &Retractor{}
	for _, a := range []action.Action{
		retractOf("", "x"),
		retractOf("5/6", "x"),
		retractOf("5"),
		{Kind: action.CancelRun, Target: action.VikunjaTask(5), Detail: "x"},
	} {
		if err := r.Execute(ctx, a); !worker.IsPermanent(err) {
			t.Errorf("Execute(%s %s %q) = %v, want permanent", a.Kind, a.Target, a.Detail, err)
		}
	}
}
