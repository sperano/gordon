package submit

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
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
	want := []string{prFollowUpTask, prReviewTask, "grdn-7-gordon-impl-opus"}
	slices.Sort(want)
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
