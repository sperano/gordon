package route_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// planDelivery is the delivery key of the plan commands these tests
// send on task 5.
const planDelivery = "command/task/5/" + cmdKey

// planRouter is choicesRouter with the dispatch defaults cores-2 and
// 8Gi.
func planRouter() route.Router {
	r := choicesRouter()
	r.Choices.DefaultCores, r.Choices.DefaultMemory = "cores-2", "8Gi"
	return r
}

// oneTaskPlan is revision 2 of a one-task plan choosing want.
func oneTaskPlan(want route.PlanChoices) route.PlanRevision {
	return route.PlanRevision{Revision: 2, Title: "Add Italian", Brief: "Translate the web app.",
		Shape: route.PlanShapeTask, Task: want}
}

// planState is the fresh state of task 5 with rev as its plan's latest
// revision, no subtask and no setting.
func planState(rev route.PlanRevision) route.State {
	return route.State{Task: openTask(nil), AgentSubtasks: &route.AgentSubtasks{}, Defaults: &route.ProjectDefaults{},
		TaskResources: &route.Resources{}, Plan: &route.PlanState{Latest: rev.Revision, Revision: &rev}}
}

func approvePlan(revision int) event.Command {
	return event.Command{Name: event.CommandApprovePlan, Revision: revision}
}

// applyOf is the plan an apply-plan action applies.
func applyOf(t *testing.T, a action.Action) route.PlanApply {
	t.Helper()
	var p route.PlanApply
	if err := json.Unmarshal([]byte(a.Detail), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestApprovePlanOneTask: a one-task plan's approval resolves every
// inherited default (the project's auto_assign_variant, its effort, the
// dispatch's cores and memory), records them with the approval under the
// command's delivery key, takes the task out of waiting on the owner and
// queues the apply-plan action that adopts the title and brief, writes
// the choices and starts the task.
func TestApprovePlanOneTask(t *testing.T) {
	d, fd := decideCmd(t, planRouter(), approvePlan(2), planState(oneTaskPlan(route.PlanChoices{})), replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	want := route.PlanChoices{Agent: "claude-opus", Effort: "medium", Cores: "cores-2", Memory: "8Gi"}
	if got := keys(fd.Actions); !reflect.DeepEqual(got, []string{"apply-plan:task/5:2"}) {
		t.Fatalf("actions %v", got)
	}
	wantApply := route.PlanApply{Title: "Add Italian", Description: "Translate the web app.", Choices: &want, Start: true}
	if got := applyOf(t, fd.Actions[0]); !reflect.DeepEqual(got, wantApply) {
		t.Errorf("apply %+v, want %+v", got, wantApply)
	}
	wantPlan := &route.PlanApproval{Task: 5, Revision: 2, By: planDelivery, Resolved: route.PlanResolved{Task: &want}}
	if !reflect.DeepEqual(d.Plan, wantPlan) {
		t.Errorf("plan %+v, want %+v", d.Plan, wantPlan)
	}
	wantStatus := &route.StatusChange{TaskID: 5, Status: route.StatusBacklog, From: []string{route.StatusWaitingOnYou}}
	if !reflect.DeepEqual(d.StatusChange, wantStatus) {
		t.Errorf("status %+v, want %+v", d.StatusChange, wantStatus)
	}
	if d.Subtasks != nil {
		t.Errorf("subtask writes %+v, want none", d.Subtasks)
	}
}

// TestApprovePlanDefaultPrecedence: each choice the revision leaves out
// takes the task's own, then the project's, then the global, then the
// dispatch's default, a default the configuration no longer lists
// skipped as a run skips it; the project's default effort goes with its
// default agent only.
func TestApprovePlanDefaultPrecedence(t *testing.T) {
	for _, c := range []struct {
		name string
		want route.PlanChoices
		st   func(*route.State)
		got  route.PlanChoices
	}{
		{"the revision's own", route.PlanChoices{Agent: "claude-sonnet", Effort: "high", Cores: "cores-8", Memory: "16Gi"},
			func(st *route.State) {
				st.Task.Assignees = []string{"gpt-sol"}
				*st.TaskResources = route.Resources{Cores: "cores-2", Memory: "8Gi"}
			}, route.PlanChoices{Agent: "claude-sonnet", Effort: "high", Cores: "cores-8", Memory: "16Gi"}},
		{"the task's agent and row", route.PlanChoices{}, func(st *route.State) {
			st.Task.Assignees = []string{"gpt-sol"}
			*st.TaskResources = route.Resources{Cores: "cores-8", Memory: "16Gi", DefaultCores: "cores-2"}
			*st.Defaults = route.ProjectDefaults{Agent: "claude-fable", Effort: "high"}
		}, route.PlanChoices{Agent: "gpt-sol", Effort: "medium", Cores: "cores-8", Memory: "16Gi"}},
		{"the project's", route.PlanChoices{}, func(st *route.State) {
			*st.TaskResources = route.Resources{DefaultCores: "cores-8", DefaultMemory: "16Gi",
				GlobalDefaultCores: "cores-2", GlobalDefaultMemory: "8Gi"}
			*st.Defaults = route.ProjectDefaults{Agent: "claude-fable", Effort: "high"}
		}, route.PlanChoices{Agent: "claude-fable", Effort: "high", Cores: "cores-8", Memory: "16Gi"}},
		{"another agent's own effort", route.PlanChoices{Agent: "claude-sonnet"}, func(st *route.State) {
			*st.Defaults = route.ProjectDefaults{Agent: "claude-fable", Effort: "high"}
		}, route.PlanChoices{Agent: "claude-sonnet", Effort: "medium", Cores: "cores-2", Memory: "8Gi"}},
		{"the global over an unlisted project default", route.PlanChoices{}, func(st *route.State) {
			*st.TaskResources = route.Resources{DefaultCores: "cores-64", DefaultMemory: "1Ti",
				GlobalDefaultCores: "cores-8", GlobalDefaultMemory: "16Gi"}
		}, route.PlanChoices{Agent: "claude-opus", Effort: "medium", Cores: "cores-8", Memory: "16Gi"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := planState(oneTaskPlan(c.want))
			c.st(&st)
			d, fd := decideCmd(t, planRouter(), approvePlan(2), st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			if d.Plan == nil || !reflect.DeepEqual(*d.Plan.Resolved.Task, c.got) {
				t.Fatalf("resolved %+v, want %+v", d.Plan, c.got)
			}
			if got := applyOf(t, fd.Actions[0]); !reflect.DeepEqual(*got.Choices, c.got) {
				t.Errorf("applied %+v, want %+v", got.Choices, c.got)
			}
		})
	}
}

// TestApprovePlanWithoutDispatchDefaults: with no default configured at
// any level, the cores and memory resolve to none, which leaves the
// run's resources as composed.
func TestApprovePlanWithoutDispatchDefaults(t *testing.T) {
	d, fd := decideCmd(t, choicesRouter(), approvePlan(2), planState(oneTaskPlan(route.PlanChoices{})), replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	want := route.PlanChoices{Agent: "claude-opus", Effort: "medium"}
	if d.Plan == nil || !reflect.DeepEqual(*d.Plan.Resolved.Task, want) {
		t.Errorf("resolved %+v, want %+v", d.Plan, want)
	}
}

// TestApprovePlanRefusals: every refusal reason, exactly, and none
// writes anything: no action, no approval, no status change.
func TestApprovePlanRefusals(t *testing.T) {
	ok := oneTaskPlan(route.PlanChoices{})
	finished := route.RunRecord{Name: "grdn-5-sillage-impl-opus", Family: run.TaskImplement, TaskID: 5}
	for _, c := range []struct {
		name    string
		rev     int
		st      func(*route.State)
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"archived", 2, nil, replay.Ledger{Archived: []int64{5}}, route.Ignore, route.ReasonTaskArchived},
		{"done", 2, func(st *route.State) { st.Task.Done = true }, replay.Ledger{}, route.Ignore, route.ReasonTaskDone},
		{"an ask task", 2, func(st *route.State) { st.Task.Mode = event.NewTaskAsk }, replay.Ledger{}, route.Ignore,
			route.ReasonNotDoTask},
		{"plan unread", 2, func(st *route.State) { st.Plan = nil }, replay.Ledger{}, route.Retry,
			route.ReasonStateUnavailable},
		{"no plan", 2, func(st *route.State) { st.Plan = &route.PlanState{} }, replay.Ledger{}, route.Ignore,
			route.ReasonNoPlan},
		{"a revision never proposed", 3, nil, replay.Ledger{}, route.Reject, route.ReasonUnknownPlanRevision},
		{"a newer revision", 1, nil, replay.Ledger{}, route.Stale, route.ReasonPlanChanged},
		{"approved already", 2, func(st *route.State) { st.Plan.Approved = 2 }, replay.Ledger{}, route.Duplicate,
			route.ReasonPlanApproved},
		{"queued", 2, nil, rowStatus(route.StatusQueued), route.Ignore, route.ReasonInProgress},
		{"running", 2, nil, rowStatus(route.StatusRunning, liveRun), route.Ignore, route.ReasonInProgress},
		{"in review", 2, nil, rowStatus(route.StatusReview), route.Ignore, route.ReasonInProgress},
		{"ran before", 2, nil, rowStatus(route.StatusWaitingOnYou, finished), route.Ignore, route.ReasonInProgress},
		{"no-agent label", 2, func(st *route.State) { st.Task.Labels = []string{"no-agent"} }, replay.Ledger{},
			route.Ignore, route.ReasonNoAgentLabel},
		{"an unapproved proposal", 2, func(st *route.State) { st.AgentSubtasks.Own = route.ProposalProposed },
			replay.Ledger{}, route.Ignore, route.ReasonProposalNotApproved},
		{"defaults unread", 2, func(st *route.State) { st.Defaults = nil }, replay.Ledger{}, route.Retry,
			route.ReasonStateUnavailable},
		{"resources unread", 2, func(st *route.State) { st.TaskResources = nil }, replay.Ledger{}, route.Retry,
			route.ReasonStateUnavailable},
		{"an agent no longer configured", 2, func(st *route.State) { st.Plan.Revision.Task.Agent = "claude-2" },
			replay.Ledger{}, route.Reject, route.ReasonUnknownAgent},
		{"an effort no longer taken", 2, func(st *route.State) { st.Plan.Revision.Task.Effort = "ultra" },
			replay.Ledger{}, route.Reject, route.ReasonUnknownEffort},
		{"cores no longer configured", 2, func(st *route.State) { st.Plan.Revision.Task.Cores = "cores-64" },
			replay.Ledger{}, route.Reject, route.ReasonUnknownCores},
		{"memory no longer configured", 2, func(st *route.State) { st.Plan.Revision.Task.Memory = "1Ti" },
			replay.Ledger{}, route.Reject, route.ReasonUnknownMemory},
		{"the row's cores no longer configured", 2, func(st *route.State) { st.TaskResources.Cores = "cores-64" },
			replay.Ledger{}, route.Reject, route.ReasonUnknownCores},
		{"the row's memory no longer configured", 2, func(st *route.State) { st.TaskResources.Memory = "1Ti" },
			replay.Ledger{}, route.Reject, route.ReasonUnknownMemory},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := planState(ok)
			if c.st != nil {
				c.st(&st)
			}
			d, fd := decideCmd(t, planRouter(), approvePlan(c.rev), st, c.led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 || d.Plan != nil || d.StatusChange != nil || d.Subtasks != nil {
				t.Errorf("actions %v, plan %+v, status %+v, subtasks %+v: want none", keys(fd.Actions), d.Plan,
					d.StatusChange, d.Subtasks)
			}
		})
	}
}

// TestApprovePlanNoDefaultAgent: a revision naming no agent in a
// configuration with no default at any level is refused, not given one.
func TestApprovePlanNoDefaultAgent(t *testing.T) {
	r := planRouter()
	r.Config.DefaultVariant = ""
	for i := range r.Config.Projects {
		r.Config.Projects[i].AutoAssignVariant = ""
	}
	d, fd := decideCmd(t, r, approvePlan(2), planState(oneTaskPlan(route.PlanChoices{})), replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Reject, route.ReasonNoDefaultAgent)
	if len(fd.Actions) != 0 || d.Plan != nil {
		t.Errorf("actions %v, plan %+v: want none", keys(fd.Actions), d.Plan)
	}
}

// childrenPlan is revision 1 of a plan split into a first child with
// explicit choices and a second, blocked by it, on the defaults.
func childrenPlan() route.PlanRevision {
	return route.PlanRevision{Revision: 1, Title: "Italian", Brief: "Locale work.", Shape: route.PlanShapeChildren,
		Children: []route.PlanChild{
			{Title: "Locale infrastructure", Brief: "Fallback to English.",
				PlanChoices: route.PlanChoices{Agent: "claude-sonnet", Effort: "high", Cores: "cores-8", Memory: "16Gi"}},
			{Title: "Italian catalog", Brief: "Strings.", BlockedBy: []int{0}},
		}}
}

// TestApprovePlanChildren: a children plan's approval creates each
// child, its choices resolved, as an approved subtask of the task through
// the create-task path (the second after the first, which blocks it),
// records the resolved choices with the approval, and adopts the
// title and brief without touching the parent's choices or starting it.
func TestApprovePlanChildren(t *testing.T) {
	d, fd := decideCmd(t, planRouter(), approvePlan(1), planState(childrenPlan()), replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	first, second := route.SubtaskKey("t5.plan", 0), route.SubtaskKey("t5.plan", 1)
	wantKeys := []string{"apply-plan:task/5:1", "create-task:task/project/136:" + first,
		"create-task:task/project/136:" + second}
	if got := keys(fd.Actions); !reflect.DeepEqual(got, wantKeys) {
		t.Fatalf("actions %v, want %v", got, wantKeys)
	}
	if fd.Actions[1].After != "" || fd.Actions[2].After != fd.Actions[1].Key {
		t.Errorf("afters %q, %q: want the second create after the first", fd.Actions[1].After, fd.Actions[2].After)
	}
	if got := applyOf(t, fd.Actions[0]); !reflect.DeepEqual(got, route.PlanApply{Title: "Italian", Description: "Locale work."}) {
		t.Errorf("apply %+v: want the title and brief alone, no start", got)
	}
	explicit := route.PlanChoices{Agent: "claude-sonnet", Effort: "high", Cores: "cores-8", Memory: "16Gi"}
	defaults := route.PlanChoices{Agent: "claude-opus", Effort: "medium", Cores: "cores-2", Memory: "8Gi"}
	wantPlan := &route.PlanApproval{Task: 5, Revision: 1, By: planDelivery,
		Resolved: route.PlanResolved{Children: []route.PlanChoices{explicit, defaults}}}
	if !reflect.DeepEqual(d.Plan, wantPlan) {
		t.Errorf("plan %+v, want %+v", d.Plan, wantPlan)
	}
	for i, c := range []route.PlanChoices{explicit, defaults} {
		spec := specOf(t, fd.Actions[i+1])
		if !spec.Proposal || spec.Agent != c.Agent || spec.Effort != c.Effort || spec.Cores != c.Cores ||
			spec.Memory != c.Memory || spec.Mode != event.SubtaskDo || spec.Then != "" ||
			!reflect.DeepEqual(spec.Relations, []route.NewTaskRelation{{Kind: "parenttask", Other: 5}}) {
			t.Errorf("child %d spec %+v, want an unsent proposal of task 5 with %+v", i, spec, c)
		}
	}
	if spec := specOf(t, fd.Actions[2]); !reflect.DeepEqual(spec.SiblingBlockers, []string{first}) {
		t.Errorf("second child's blockers %v, want %v", spec.SiblingBlockers, []string{first})
	}
	wantWrites := &route.SubtaskWrites{Parent: 5, Batch: "t5.plan", Proposals: []route.NewProposal{
		{Key: first, Position: 0, Title: "Locale infrastructure", Mode: event.SubtaskDo, State: route.ProposalApproved,
			Cores: "cores-8", Memory: "16Gi"},
		{Key: second, Position: 1, Title: "Italian catalog", Mode: event.SubtaskDo, State: route.ProposalApproved,
			BlockedBy: []string{first}, Cores: "cores-2", Memory: "8Gi"}}}
	if !reflect.DeepEqual(d.Subtasks, wantWrites) {
		t.Errorf("subtask writes %+v, want %+v", d.Subtasks, wantWrites)
	}
	wantStatus := &route.StatusChange{TaskID: 5, Status: route.StatusBacklog, From: []string{route.StatusWaitingOnYou}}
	if !reflect.DeepEqual(d.StatusChange, wantStatus) {
		t.Errorf("status %+v, want %+v", d.StatusChange, wantStatus)
	}
}

// TestApprovePlanChildrenReachesTheCap: a children plan that brings the
// task's subtasks exactly to the cap is approved with every child.
func TestApprovePlanChildrenReachesTheCap(t *testing.T) {
	st := planState(childrenPlan())
	st.AgentSubtasks.Items = make([]route.AgentSubtask, route.MaxAgentSubtasksPerTask-len(childrenPlan().Children))
	d, fd := decideCmd(t, planRouter(), approvePlan(1), st, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if d.Plan == nil || d.Subtasks == nil || len(d.Subtasks.Proposals) != len(childrenPlan().Children) {
		t.Errorf("plan %+v, subtasks %+v: want the approval with both children", d.Plan, d.Subtasks)
	}
}

// TestApprovePlanAccount: a one-task plan is refused when its resolved
// agent's runner does not run the task's account, and approved when it
// does.
func TestApprovePlanAccount(t *testing.T) {
	for _, c := range []struct {
		account string
		outcome route.Outcome
		reason  string
	}{
		{"tertiary", route.Reject, route.ReasonUnknownAccount},
		{"primary", route.Act, ""},
	} {
		t.Run(c.account, func(t *testing.T) {
			r := accountsRouter()
			r.Choices = planRouter().Choices
			st := planState(oneTaskPlan(route.PlanChoices{Agent: "claude-opus"}))
			st.Task.Account = c.account
			d, fd := decideCmd(t, r, approvePlan(2), st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if approved := d.Plan != nil; approved != (c.outcome == route.Act) {
				t.Errorf("plan %+v, want an approval only when the account is run", d.Plan)
			}
		})
	}
}

// TestApprovePlanChildrenRefusals: a children plan is refused whole,
// with no write, on a task that is itself an agent's subtask, past the
// subtask cap, on a child's choice no longer configured, and retried
// while the subtasks are unread.
func TestApprovePlanChildrenRefusals(t *testing.T) {
	full := make([]route.AgentSubtask, route.MaxAgentSubtasksPerTask-1)
	for _, c := range []struct {
		name    string
		st      func(*route.State)
		outcome route.Outcome
		reason  string
	}{
		{"nested", func(st *route.State) { st.AgentSubtasks.Nested = true }, route.Reject, route.ReasonSubtaskDepth},
		{"past the cap", func(st *route.State) { st.AgentSubtasks.Items = full }, route.Reject, route.ReasonSubtaskCap},
		{"subtasks unread", func(st *route.State) { st.AgentSubtasks = nil }, route.Retry, route.ReasonStateUnavailable},
		{"a child's agent no longer configured", func(st *route.State) {
			st.Plan.Revision.Children[1].Agent = "claude-2"
		}, route.Reject, route.ReasonUnknownAgent},
		{"a child's memory no longer configured", func(st *route.State) {
			st.Plan.Revision.Children[1].Memory = "1Ti"
		}, route.Reject, route.ReasonUnknownMemory},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := planState(childrenPlan())
			c.st(&st)
			d, fd := decideCmd(t, planRouter(), approvePlan(1), st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 || d.Plan != nil || d.Subtasks != nil || d.StatusChange != nil {
				t.Errorf("actions %v, plan %+v, subtasks %+v, status %+v: want none", keys(fd.Actions), d.Plan,
					d.Subtasks, d.StatusChange)
			}
		})
	}
}

// TestKeepPlan: keeping the latest revision changes nothing (its
// transcript entry is all it does); it is refused as an approval's
// revision checks refuse, and on the approved revision, no draft.
func TestKeepPlan(t *testing.T) {
	keep := func(revision int) event.Command {
		return event.Command{Name: event.CommandKeepPlan, Revision: revision}
	}
	for _, c := range []struct {
		name    string
		rev     int
		st      func(*route.State)
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"the latest", 2, nil, replay.Ledger{}, route.Act, ""},
		{"while waiting on the owner", 2, nil, rowStatus(route.StatusWaitingOnYou), route.Act, ""},
		{"archived", 2, nil, replay.Ledger{Archived: []int64{5}}, route.Ignore, route.ReasonTaskArchived},
		{"done", 2, func(st *route.State) { st.Task.Done = true }, replay.Ledger{}, route.Ignore, route.ReasonTaskDone},
		{"no plan", 2, func(st *route.State) { st.Plan = &route.PlanState{} }, replay.Ledger{}, route.Ignore,
			route.ReasonNoPlan},
		{"a revision never proposed", 3, nil, replay.Ledger{}, route.Reject, route.ReasonUnknownPlanRevision},
		{"a newer revision", 1, nil, replay.Ledger{}, route.Stale, route.ReasonPlanChanged},
		{"the approved revision", 2, func(st *route.State) { st.Plan.Approved = 2 }, replay.Ledger{}, route.Ignore,
			route.ReasonPlanApproved},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := planState(oneTaskPlan(route.PlanChoices{}))
			if c.st != nil {
				c.st(&st)
			}
			d, fd := decideCmd(t, planRouter(), keep(c.rev), st, c.led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 || d.Plan != nil || d.StatusChange != nil || d.Subtasks != nil {
				t.Errorf("actions %v, plan %+v, status %+v, subtasks %+v: want none", keys(fd.Actions), d.Plan,
					d.StatusChange, d.Subtasks)
			}
		})
	}
}

// TestPlanCommandReads: a plan command reads its task's plan and the
// revision it names; an approval also reads its subtasks and its
// project's settings, a keep neither.
func TestPlanCommandReads(t *testing.T) {
	r := planRouter()
	for _, c := range []struct {
		cmd      event.Command
		subtasks bool
	}{
		{approvePlan(3), true},
		{event.Command{Name: event.CommandKeepPlan, Revision: 3}, false},
	} {
		ev, err := event.Parse(cmd(t, c.cmd))
		if err != nil {
			t.Fatal(err)
		}
		got := r.Reads(ev)
		if got.Plan != 3 || got.AgentSubtasks != c.subtasks || got.SubtaskDefaults != c.subtasks {
			t.Errorf("%s reads %+v, want plan 3, subtasks and defaults %v", c.cmd.Name, got, c.subtasks)
		}
	}
}
