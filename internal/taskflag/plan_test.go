package taskflag

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// fakePlans records each ApplyPlan and answers PlanApplied from applied.
type fakePlans struct {
	applied map[int64]int
	err     error
	calls   []planCall
}

type planCall struct {
	task     int64
	revision int
	apply    route.PlanApply
	by       string
}

func (f *fakePlans) ApplyPlan(_ context.Context, task int64, revision int, apply route.PlanApply, by string) (bool, error) {
	f.calls = append(f.calls, planCall{task, revision, apply, by})
	if f.err != nil {
		return false, f.err
	}
	f.applied[task] = revision
	return true, nil
}

func (f *fakePlans) PlanApplied(_ context.Context, task int64, revision int) (bool, error) {
	return f.applied[task] == revision, f.err
}

// planAction is task 7's apply-plan action of revision 2.
func planAction(detail string) action.Action {
	a := action.New(action.ApplyPlan, action.Task(7), "2")
	a.Detail = detail
	return a
}

// TestPlanApplierApplies: Execute applies the action's plan, by the
// configured owner, and Recover reports it applied once it is.
func TestPlanApplierApplies(t *testing.T) {
	f := &fakePlans{applied: map[int64]int{}}
	p := PlanApplier{Store: f, By: "eric"}
	ctx := context.Background()
	a := planAction(`{"title":"T","description":"B","choices":{"agent":"claude-opus","effort":"high","cores":"cores-2",` +
		`"memory":"8Gi"},"start":true}`)
	if done, err := p.Recover(ctx, a); done || err != nil {
		t.Fatalf("Recover before = %v, %v; want false", done, err)
	}
	if err := p.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	want := []planCall{{7, 2, route.PlanApply{Title: "T", Description: "B", Start: true,
		Choices: &route.PlanChoices{Agent: "claude-opus", Effort: "high", Cores: "cores-2", Memory: "8Gi"}}, "eric"}}
	if !reflect.DeepEqual(f.calls, want) {
		t.Errorf("calls %+v, want %+v", f.calls, want)
	}
	if done, err := p.Recover(ctx, a); !done || err != nil {
		t.Errorf("Recover after = %v, %v; want true", done, err)
	}
}

// TestPlanApplierFailures: a malformed action and a revision never
// approved fail for good; a store failure is retried.
func TestPlanApplierFailures(t *testing.T) {
	ctx := context.Background()
	ok := `{"title":"T","description":"B"}`
	bad := map[string]action.Action{
		"no title":      planAction(`{"title":" ","description":"B"}`),
		"bad detail":    planAction(`{`),
		"bad revision":  func() action.Action { a := planAction(ok); a.Value = "x"; return a }(),
		"zero revision": func() action.Action { a := planAction(ok); a.Value = "0"; return a }(),
		"not a task":    func() action.Action { a := planAction(ok); a.Target = "task/project/3"; return a }(),
		"another kind":  func() action.Action { a := planAction(ok); a.Kind = action.SetMode; return a }(),
	}
	for name, a := range bad {
		f := &fakePlans{applied: map[int64]int{}}
		if err := (PlanApplier{Store: f}).Execute(ctx, a); !outcome.IsPermanent(err) || len(f.calls) != 0 {
			t.Errorf("%s: Execute = %v with %d writes, want a permanent failure and none", name, err, len(f.calls))
		}
	}
	unapproved := &fakePlans{applied: map[int64]int{}, err: store.ErrNoPlanApproval}
	if err := (PlanApplier{Store: unapproved}).Execute(ctx, planAction(ok)); !outcome.IsPermanent(err) ||
		!errors.Is(err, store.ErrNoPlanApproval) {
		t.Errorf("unapproved: Execute = %v, want a permanent ErrNoPlanApproval", err)
	}
	down := &fakePlans{applied: map[int64]int{}, err: errors.New("down")}
	if err := (PlanApplier{Store: down}).Execute(ctx, planAction(ok)); err == nil || outcome.IsPermanent(err) {
		t.Errorf("store down: Execute = %v, want a retried failure", err)
	}
}
