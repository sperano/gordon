package submit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// The pull-request runs of task 7 a cancel names.
const (
	prFollowUpTask = "grdn-7-gordon-fu-r12-c9"
	prReviewTask   = "grdn-7-gordon-12-pr-challenger-0123abcd"
	prEndedReview  = "grdn-7-gordon-12-idiomatic-go-0123abcd"
	prGoneConflict = "grdn-7-gordon-conflict-12-89abcdef-01"
)

// TestCancelDeletesTheNamedPullRequestTasks: a cancel also deletes the
// live Task of each run it names, a role-labelled follow-up or review
// included, never a named run's finished Task, nor a role-labelled Task
// it does not name; a named run with no Task is skipped.
func TestCancelDeletesTheNamedPullRequestTasks(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	for _, tk := range []kelos.Task{
		agentTask("grdn-7-gordon-impl-opus", "7", "", kelos.PhaseRunning),
		agentTask(prFollowUpTask, "7", "pr-followup", kelos.PhaseRunning),
		agentTask(prReviewTask, "7", ReviewRole, kelos.PhasePending),
		agentTask(prEndedReview, "7", ReviewRole, kelos.PhaseSucceeded),
		agentTask("grdn-7-gordon-fu-r12-c10", "7", "pr-followup", kelos.PhaseRunning),
	} {
		e.kelos.Put(tk)
	}
	c := &Canceller{Store: e.store, Kelos: e.api}
	a := cancelOf("7", prReviewTask, prFollowUpTask, prEndedReview, prGoneConflict)
	if applied, err := c.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v", applied, err)
	}
	if err := c.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	// The agent Tasks under the admission lock, then the named ones.
	want := []string{"grdn-7-gordon-impl-opus", prReviewTask, prFollowUpTask}
	if got := e.kelos.Deletes(); !slices.Equal(got, want) {
		t.Fatalf("deleted %v, want %v", got, want)
	}
	if applied, err := c.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v", applied, err)
	}
}

// cancelGetFails is a Kelos API whose Get fails with err.
type cancelGetFails struct {
	Deleter
	err error
}

func (g cancelGetFails) Get(context.Context, string) (kelos.Task, json.RawMessage, error) {
	return kelos.Task{}, nil, g.err
}

// TestCancelGetFailure: when a named run's Task cannot be read, Execute
// deletes nothing and returns the error, permanent for a refusal, and
// Recover reports the cancel not applied.
func TestCancelGetFailure(t *testing.T) {
	for _, f := range kelosFailures {
		t.Run(f.name, func(t *testing.T) {
			e := newEnv(t, dispatch.Limits{})
			e.kelos.Put(agentTask(prFollowUpTask, "7", "pr-followup", kelos.PhaseRunning))
			c := &Canceller{Store: e.store, Kelos: cancelGetFails{Deleter: e.api, err: f.err}}
			a := cancelOf("7", prFollowUpTask)
			if err := c.Execute(ctx, a); !errors.Is(err, f.err) || outcome.IsPermanent(err) != f.permanent {
				t.Fatalf("Execute = %v, want %v, permanent %v", err, f.err, f.permanent)
			}
			if applied, err := c.Recover(ctx, a); applied || !errors.Is(err, f.err) {
				t.Fatalf("Recover = %v, %v; want not applied, %v", applied, err, f.err)
			}
			if got := e.kelos.Deletes(); len(got) != 0 {
				t.Fatalf("deleted %v, want none", got)
			}
		})
	}
}

// recreateOnGet is the Kelos API with a named run's Task recreated under
// its name right after it is read.
type recreateOnGet struct {
	Deleter
	srv  interface{ Put(kelos.Task) }
	task kelos.Task
}

func (r recreateOnGet) Get(ctx context.Context, name string) (kelos.Task, json.RawMessage, error) {
	t, raw, err := r.Deleter.Get(ctx, name)
	r.srv.Put(r.task) // a new uid under the same name
	return t, raw, err
}

// TestCancelNeverDeletesANamedTaskRecreatedSinceTheGet: a named run's
// Task is deleted by the uid its read saw, so the newer Task stays and
// the cancellation is retried (not dead-lettered) to read it again.
func TestCancelNeverDeletesANamedTaskRecreatedSinceTheGet(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	tk := agentTask(prReviewTask, "7", ReviewRole, kelos.PhaseRunning)
	e.kelos.Put(tk)
	c := &Canceller{Store: e.store, Kelos: recreateOnGet{Deleter: e.api, srv: e.kelos, task: tk}}
	err := c.Execute(ctx, cancelOf("7", prReviewTask))
	var ke *kelos.Error
	if !errors.As(err, &ke) || ke.Status != http.StatusConflict || ke.Reason != kelostest.ReasonConflict ||
		outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want a retried Conflict", err)
	}
	if got := e.kelos.Deletes(); len(got) != 0 {
		t.Fatalf("deleted %v, a Task the read never saw", got)
	}
}

// admissionProbe is the store recording whether its admission lock is
// held.
type admissionProbe struct {
	*store.Store
	held *bool
}

func (p admissionProbe) WithAdmission(ctx context.Context, fn func(context.Context) error) error {
	return p.Store.WithAdmission(ctx, func(ctx context.Context) error {
		*p.held = true
		defer func() { *p.held = false }()
		return fn(ctx)
	})
}

// getProbe is the Kelos API recording the names it reads while the
// admission lock is held.
type getProbe struct {
	Deleter
	held   *bool
	locked *[]string
}

func (g getProbe) Get(ctx context.Context, name string) (kelos.Task, json.RawMessage, error) {
	if *g.held {
		*g.locked = append(*g.locked, name)
	}
	return g.Deleter.Get(ctx, name)
}

// TestCancelReadsTheNamedTasksAfterTheAdmissionLock: neither Execute nor
// Recover reads a named run's Task while holding the admission lock, and
// both still reach it: Execute deletes it, Recover then reports the
// cancel applied.
func TestCancelReadsTheNamedTasksAfterTheAdmissionLock(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	e.kelos.Put(agentTask(prFollowUpTask, "7", "pr-followup", kelos.PhaseRunning))
	var held bool
	var locked []string
	c := &Canceller{Store: admissionProbe{Store: e.store, held: &held},
		Kelos: getProbe{Deleter: e.api, held: &held, locked: &locked}}
	a := cancelOf("7", prFollowUpTask)
	if applied, err := c.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v; want not applied", applied, err)
	}
	if err := c.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if applied, err := c.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v; want applied", applied, err)
	}
	if got := e.kelos.Deletes(); !slices.Equal(got, []string{prFollowUpTask}) {
		t.Fatalf("deleted %v, want %v", got, []string{prFollowUpTask})
	}
	if len(locked) != 0 {
		t.Fatalf("read %v under the admission lock, want none", locked)
	}
}
