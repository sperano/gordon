package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// setMode is a set-mode command giving mode and target.
func setMode(mode string, target profile.OpsTarget) event.Command {
	return event.Command{Name: event.CommandSetMode, Mode: mode, OpsTarget: string(target)}
}

// modeTask is task opsTask of hollingsworth in mode, with target for an
// ops task.
func modeTask(mode string, target profile.OpsTarget, labels ...string) *event.Task {
	t := fresh(opsTask, hollingsworthID, labels, "claude-opus")
	t.Mode, t.OpsTarget = mode, string(target)
	return t
}

// TestCommandSetMode: the owner's web set-mode gives a do task the ops
// mode with a target its project is covered by, moves an ops task to
// another target or back to do, through one set-mode action per command
// (an earlier one may still be queued, so the task's current mode acts
// too); it changes no status.
func TestCommandSetMode(t *testing.T) {
	cases := []struct {
		name  string
		task  *event.Task
		c     event.Command
		value string
	}{
		{"do to cluster", modeTask(event.NewTaskDo, ""), setMode(event.SetModeOps, profile.TargetCluster), "ops:cluster"},
		{"do to aws", modeTask(event.NewTaskDo, ""), setMode(event.SetModeOps, profile.TargetAWS), "ops:aws"},
		{"cluster to ansible", modeTask(event.NewTaskOps, profile.TargetCluster),
			setMode(event.SetModeOps, profile.TargetAnsible), "ops:ansible"},
		{"ops back to do", modeTask(event.NewTaskOps, profile.TargetAWS), setMode(event.SetModeDo, ""), "do"},
		{"the same mode", modeTask(event.NewTaskOps, profile.TargetAWS), setMode(event.SetModeOps, profile.TargetAWS),
			"ops:aws"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := opsRouter().DecideAuthenticated(webCmd(t, c.c), route.State{Task: c.task}, replay.Ledger{})
			fd := family(t, d)
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []action.Action{{Key: "set-mode:task/5:" + c.value + ":web-" + cmdKey, Kind: action.SetMode,
				Target: "task/5", Value: c.value}}
			if !slices.Equal(fd.Actions, want) {
				t.Errorf("actions %+v, want %+v", fd.Actions, want)
			}
			if d.StatusChange != nil || len(d.Requeue) != 0 {
				t.Errorf("status change %+v, requeue %+v, want none", d.StatusChange, d.Requeue)
			}
		})
	}
}

// TestCommandSetModeRefusals: a set-mode writes nothing on a done task,
// an ask or a plan task, while one of the task's runs is live, or for a
// target that does not cover the task's project.
func TestCommandSetModeRefusals(t *testing.T) {
	done := modeTask(event.NewTaskDo, "")
	done.Done = true
	elsewhere := opsRouter()
	elsewhere.Config.Policy.AWSApplyProjects = []string{"vigie"}
	cases := []struct {
		name   string
		r      route.Router
		task   *event.Task
		c      event.Command
		led    replay.Ledger
		reason string
	}{
		{"done", opsRouter(), done, setMode(event.SetModeOps, profile.TargetCluster), replay.Ledger{}, route.ReasonTaskDone},
		{"ask task", opsRouter(), modeTask(event.NewTaskAsk, ""), setMode(event.SetModeOps, profile.TargetCluster),
			replay.Ledger{}, route.ReasonModeNotSettable},
		{"plan task", opsRouter(), modeTask(event.NewTaskDiscuss, "", "discuss"),
			setMode(event.SetModeOps, profile.TargetCluster), replay.Ledger{}, route.ReasonModeNotSettable},
		{"plan label on a do task", opsRouter(), modeTask(event.NewTaskDo, "", "discuss"), setMode(event.SetModeDo, ""),
			replay.Ledger{}, route.ReasonModeNotSettable},
		{"target off", router(), modeTask(event.NewTaskDo, ""), setMode(event.SetModeOps, profile.TargetCluster),
			replay.Ledger{}, route.ReasonOpsNotCovered},
		{"target covers another project", elsewhere, modeTask(event.NewTaskDo, ""),
			setMode(event.SetModeOps, profile.TargetAWS), replay.Ledger{}, route.ReasonOpsNotCovered},
		{"live run", opsRouter(), modeTask(event.NewTaskDo, ""), setMode(event.SetModeOps, profile.TargetCluster),
			replay.Ledger{Runs: []route.RunRecord{{Name: "grdn-5-hollingsworth-impl-opus", Active: true, Exists: true,
				Family: run.TaskImplement, TaskID: opsTask}}}, route.ReasonRunActive},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := c.r.DecideAuthenticated(webCmd(t, c.c), route.State{Task: c.task}, c.led)
			fd := family(t, d)
			expectFamily(t, fd, run.TaskCommand, route.Ignore, c.reason)
			if len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("refused set-mode writes %+v, status %+v", fd.Actions, d.StatusChange)
			}
		})
	}
}

// TestSetModeIsTheOwnersWebCommand: a set-mode on any row but the web
// app's (an agent's, an ask's, the /v2/ API's, Gordon's own) is refused
// as malformed before any routing, and so is an ops create-task.
func TestSetModeIsTheOwnersWebCommand(t *testing.T) {
	ops := setMode(event.SetModeOps, profile.TargetCluster)
	ops.Task = opsTask
	keyed := func(key string) event.Command { c := ops; c.Key = key; return c }
	agent := map[string]string{event.AgentCommandHeader: "agent"}
	ask := map[string]string{event.AgentCommandHeader: "agent", event.AskCommandHeader: "claude-opus"}
	web := map[string]string{event.WebCommandHeader: string(event.CommandSetMode)}
	opsTaskSpec := event.CommandNewTask{Title: "rotate", Mode: event.NewTaskOps, OpsTarget: "cluster"}
	agentCreate := event.Command{Key: event.AgentKeyPrefix + "create-1", Name: event.CommandCreateTask,
		Project: "hollingsworth", NewTask: &opsTaskSpec}
	cases := map[string]event.Delivery{
		"agent's":                 commandRow(t, keyed(event.AgentKeyPrefix+"set-1"), agent),
		"ask's":                   commandRow(t, keyed(event.AskKeyPrefix+"set-1"), ask),
		"v2 API's":                commandRow(t, keyed(cmdKey), nil),
		"Gordon's":                commandRow(t, keyed(event.SyntheticKeyPrefix+"set-1"), map[string]string{event.SyntheticHeader: "s"}),
		"web header, other key":   commandRow(t, keyed(cmdKey), web),
		"agent's ops create-task": commandRow(t, agentCreate, agent),
	}
	for name, d := range cases {
		t.Run(name, func(t *testing.T) {
			dec := opsRouter().DecideAuthenticated(d, route.State{Task: modeTask(event.NewTaskDo, ""),
				Defaults: &route.ProjectDefaults{}}, replay.Ledger{})
			expect(t, dec, route.Reject, route.ReasonMalformed)
			if len(dec.Families) != 0 {
				t.Errorf("refused command decided %+v", dec.Families)
			}
		})
	}
}

// TestCommandCreateOpsTask: the owner's web create-task of an ops task
// with a target covering its project records the mode and the target;
// one whose target does not cover the project is refused.
func TestCommandCreateOpsTask(t *testing.T) {
	create := func(project, target string) event.Delivery {
		return webCmd(t, event.Command{Name: event.CommandCreateTask, Project: project,
			NewTask: &event.CommandNewTask{Title: "rotate", Mode: event.NewTaskOps, OpsTarget: target, Send: true}})
	}
	st := route.State{Defaults: &route.ProjectDefaults{Agent: "claude-opus"}}
	d := opsRouter().DecideAuthenticated(create("hollingsworth", "aws"), st, replay.Ledger{})
	spec := createSpec(t, d)
	if spec.Mode != event.NewTaskOps || spec.OpsTarget != "aws" || spec.Then != route.ThenStart || len(spec.Labels) != 0 {
		t.Fatalf("ops create-task spec %+v", spec)
	}
	for name, c := range map[string]struct {
		r       route.Router
		project string
	}{
		"uncovered project": {opsRouter(), "vigie"},
		"target off":        {router(), "hollingsworth"},
	} {
		t.Run(name, func(t *testing.T) {
			d := c.r.DecideAuthenticated(create(c.project, "aws"), st, replay.Ledger{})
			expectFamily(t, family(t, d), run.TaskCommand, route.Reject, route.ReasonOpsNotCovered)
		})
	}
}

// TestNewTaskModeIgnoresAnOpsDefault: a project default of ops (no
// setting takes it) gives a new task naming no mode do.
func TestNewTaskModeIgnoresAnOpsDefault(t *testing.T) {
	r := opsRouter()
	proj, _ := r.Config.Project(hollingsworthID)
	spec, reason := r.NewTask(proj, route.ProjectDefaults{Agent: "claude-opus", Mode: event.NewTaskOps},
		event.CommandNewTask{Title: "t"})
	if reason != "" || spec.Mode != event.NewTaskDo || spec.OpsTarget != "" {
		t.Fatalf("spec %+v, reason %q, want a do task", spec, reason)
	}
}
