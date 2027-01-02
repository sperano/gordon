package route_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// approvePlanWith is the owner's approval of revision with the choices
// over in place of the revision's.
func approvePlanWith(revision int, over event.CommandPlanChoices) event.Command {
	c := approvePlan(revision)
	c.PlanChoices = &over
	return c
}

// TestApprovePlanWithChoices: each choice the approval gives replaces
// the revision's, the task's and the defaults', the others resolving as
// without one; the approval records, and the apply-plan action writes,
// what was approved.
func TestApprovePlanWithChoices(t *testing.T) {
	revision := route.PlanChoices{Agent: "claude-sonnet", Effort: "high", Cores: "cores-8", Memory: "16Gi"}
	for _, c := range []struct {
		name string
		want route.PlanChoices
		over event.CommandPlanChoices
		st   func(*route.State)
		got  route.PlanChoices
	}{
		{"every choice over the revision's", revision,
			event.CommandPlanChoices{Agent: "gpt-sol", Effort: "low", Cores: "cores-2", Memory: "8Gi"}, nil,
			route.PlanChoices{Agent: "gpt-sol", Effort: "low", Cores: "cores-2", Memory: "8Gi"}},
		{"the effort alone", revision, event.CommandPlanChoices{Effort: "xhigh"}, nil,
			route.PlanChoices{Agent: "claude-sonnet", Effort: "xhigh", Cores: "cores-8", Memory: "16Gi"}},
		{"the agent over the task's, the effort its own", route.PlanChoices{},
			event.CommandPlanChoices{Agent: "claude-sonnet"},
			func(st *route.State) { st.Task.Assignees = []string{"gpt-sol"} },
			route.PlanChoices{Agent: "claude-sonnet", Effort: "medium", Cores: "cores-2", Memory: "8Gi"}},
		{"the cores and memory over the task row's", route.PlanChoices{},
			event.CommandPlanChoices{Cores: "cores-2", Memory: "8Gi"},
			func(st *route.State) { *st.TaskResources = route.Resources{Cores: "cores-8", Memory: "16Gi"} },
			route.PlanChoices{Agent: "claude-opus", Effort: "medium", Cores: "cores-2", Memory: "8Gi"}},
		{"the effort over the task's", route.PlanChoices{}, event.CommandPlanChoices{Effort: "low"},
			func(st *route.State) { st.Task.Effort = "high" },
			route.PlanChoices{Agent: "claude-opus", Effort: "low", Cores: "cores-2", Memory: "8Gi"}},
		{"the agent over the revision's, the effort the task's", route.PlanChoices{Agent: "gpt-sol"},
			event.CommandPlanChoices{Agent: "claude-sonnet"},
			func(st *route.State) { st.Task.Effort = "high" },
			route.PlanChoices{Agent: "claude-sonnet", Effort: "high", Cores: "cores-2", Memory: "8Gi"}},
		{"no choice given", revision, event.CommandPlanChoices{}, nil, revision},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := planState(oneTaskPlan(c.want))
			if c.st != nil {
				c.st(&st)
			}
			d, fd := decideCmd(t, planRouter(), approvePlanWith(2, c.over), st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			wantPlan := &route.PlanApproval{Task: 5, Revision: 2, By: planDelivery,
				Resolved: route.PlanResolved{Task: &c.got}}
			if !reflect.DeepEqual(d.Plan, wantPlan) {
				t.Fatalf("plan %+v, want %+v", d.Plan, wantPlan)
			}
			wantApply := route.PlanApply{Title: "Add Italian", Description: "Translate the web app.", Choices: &c.got,
				Start: true}
			if got := applyOf(t, fd.Actions[0]); !reflect.DeepEqual(got, wantApply) {
				t.Errorf("apply %+v, want %+v", got, wantApply)
			}
		})
	}
}

// TestApprovePlanChoiceRefusals: a choice the approval gives that the
// trusted configuration does not list, or that its agent's runner does
// not take, is refused, never replaced, with no write.
func TestApprovePlanChoiceRefusals(t *testing.T) {
	for _, c := range []struct {
		name   string
		over   event.CommandPlanChoices
		st     func(*route.State)
		reason string
	}{
		{"an unknown agent", event.CommandPlanChoices{Agent: "claude-2"}, nil, route.ReasonUnknownAgent},
		{"an unknown effort", event.CommandPlanChoices{Effort: "ultra"}, nil, route.ReasonUnknownEffort},
		{"an effort the agent's runner does not take", event.CommandPlanChoices{Agent: "gpt-sol", Effort: "max"}, nil,
			route.ReasonUnknownEffort},
		{"an agent the revision's effort does not fit", event.CommandPlanChoices{Agent: "deepseek"},
			func(st *route.State) { st.Plan.Revision.Task.Effort = "high" }, route.ReasonUnknownEffort},
		{"an agent the task's effort does not fit", event.CommandPlanChoices{Agent: "gpt-sol"},
			func(st *route.State) { st.Task.Effort = "max" }, route.ReasonUnknownEffort},
		{"unknown cores", event.CommandPlanChoices{Cores: "cores-64"}, nil, route.ReasonUnknownCores},
		{"unknown memory", event.CommandPlanChoices{Memory: "1Ti"}, nil, route.ReasonUnknownMemory},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := planState(oneTaskPlan(route.PlanChoices{}))
			if c.st != nil {
				c.st(&st)
			}
			d, fd := decideCmd(t, planRouter(), approvePlanWith(2, c.over), st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Reject, c.reason)
			if len(fd.Actions) != 0 || d.Plan != nil || d.StatusChange != nil {
				t.Errorf("actions %v, plan %+v, status %+v: want none", keys(fd.Actions), d.Plan, d.StatusChange)
			}
		})
	}
}

// TestApprovePlanChoiceAccount: an agent the approval gives whose
// runner does not run the task's account is refused.
func TestApprovePlanChoiceAccount(t *testing.T) {
	r := accountsRouter()
	r.Choices = planRouter().Choices
	st := planState(oneTaskPlan(route.PlanChoices{}))
	st.Task.Account = "tertiary"
	d, fd := decideCmd(t, r, approvePlanWith(2, event.CommandPlanChoices{Agent: "claude-opus"}), st, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Reject, route.ReasonUnknownAccount)
	if d.Plan != nil {
		t.Errorf("plan %+v, want none", d.Plan)
	}
}

// TestApprovePlanChildrenChoices: a children plan's approval giving any
// choice is rejected whole (per-child choices are the revision's), and
// one giving none is approved.
func TestApprovePlanChildrenChoices(t *testing.T) {
	for _, over := range []event.CommandPlanChoices{{Agent: "claude-opus"}, {Effort: "high"}, {Cores: "cores-2"},
		{Memory: "8Gi"}} {
		d, fd := decideCmd(t, planRouter(), approvePlanWith(1, over), planState(childrenPlan()), replay.Ledger{})
		expectFamily(t, fd, run.TaskCommand, route.Reject, route.ReasonPlanChoicesChildren)
		if len(fd.Actions) != 0 || d.Plan != nil || d.Subtasks != nil || d.StatusChange != nil {
			t.Errorf("%+v: actions %v, plan %+v, subtasks %+v, status %+v: want none", over, keys(fd.Actions), d.Plan,
				d.Subtasks, d.StatusChange)
		}
	}
	d, fd := decideCmd(t, planRouter(), approvePlanWith(1, event.CommandPlanChoices{}), planState(childrenPlan()),
		replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if d.Plan == nil || len(d.Plan.Resolved.Children) != len(childrenPlan().Children) {
		t.Errorf("plan %+v, want the approval with both children", d.Plan)
	}
}

// TestApprovePlanTaskEffort: a revision leaving the effort out takes
// the task's stored effort before the project's default and the
// agent's own; a revision's effort comes first, and a stored effort the
// resolved agent's runner does not take is refused, not replaced.
func TestApprovePlanTaskEffort(t *testing.T) {
	for _, c := range []struct {
		name    string
		want    route.PlanChoices
		effort  string
		defs    route.ProjectDefaults
		outcome route.Outcome
		reason  string
		got     string
	}{
		{"over the agent's own", route.PlanChoices{}, "high", route.ProjectDefaults{}, route.Act, "", "high"},
		{"over the project's default", route.PlanChoices{},
			"low", route.ProjectDefaults{Agent: "claude-opus", Effort: "high"}, route.Act, "", "low"},
		{"under the revision's", route.PlanChoices{Effort: "xhigh"}, "low", route.ProjectDefaults{}, route.Act, "",
			"xhigh"},
		{"not taken by the revision's agent", route.PlanChoices{Agent: "deepseek"}, "high", route.ProjectDefaults{},
			route.Reject, route.ReasonUnknownEffort, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := planState(oneTaskPlan(c.want))
			st.Task.Effort, *st.Defaults = c.effort, c.defs
			d, fd := decideCmd(t, planRouter(), approvePlan(2), st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			switch {
			case c.outcome != route.Act && d.Plan != nil:
				t.Errorf("plan %+v, want none", d.Plan)
			case c.outcome == route.Act && (d.Plan == nil || d.Plan.Resolved.Task.Effort != c.got):
				t.Errorf("plan %+v, want effort %q", d.Plan, c.got)
			}
		})
	}
}
