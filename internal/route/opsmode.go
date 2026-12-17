package route

import (
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Ops-mode refusals. A task of mode ops runs its target's run, never its
// implementation run: with a target no ops mode knows, or one that does
// not cover its project, it runs nothing.
const (
	// ReasonOpsTargetUnknown refuses a start of an ops task whose target
	// is none of profile.OpsTargets (a row an older release wrote).
	ReasonOpsTargetUnknown = "ops-target-unknown"
	// ReasonOpsNotCovered refuses an ops start, a set-mode and an ops
	// create-task in a project the target does not cover.
	ReasonOpsNotCovered = "ops-target-not-covered"
	// ReasonOpsNotOwner refuses a start of an ops task that is not the
	// owner's (opsStarter). A set-mode or an ops create-task that is not
	// the owner's web command never reaches the router: Parse refuses it
	// (event.checkWebOnly).
	ReasonOpsNotOwner = "ops-not-owner"
	// ReasonModeNotSettable refuses a set-mode on an ask or a plan task:
	// only a do or an ops task changes between the two.
	ReasonModeNotSettable = "mode-not-settable"
)

// startMode is the run a task's start runs: discuss with its label,
// else its target's ops run for a task of mode ops, else
// implementation; refused is why an ops task starts nothing (its target
// unknown, or not covering its project). An ops run is the task's
// implementation run, in the implementation family.
func (r Router) startMode(proj profile.Project, t event.Task) (family run.Family, mode profile.Mode, refused string) {
	if t.HasLabel(r.Config.Policy.DiscussLabel) {
		return run.TaskDiscuss, profile.ModeDiscuss, ""
	}
	if t.Mode != event.NewTaskOps {
		return run.TaskImplement, profile.ModeImplement, ""
	}
	om, ok := r.Config.OpsTargetMode(profile.OpsTarget(t.OpsTarget))
	switch {
	case !ok:
		return run.TaskImplement, profile.ModeOps, ReasonOpsTargetUnknown
	case !om.Covers(proj.Name):
		return run.TaskImplement, om.Mode, ReasonOpsNotCovered
	}
	return run.TaskImplement, om.Mode, ""
}

// TaskMode is the mode a start of t runs in (startMode's): discuss, an
// ops target's mode, or implementation.
func (r Router) TaskMode(proj profile.Project, t event.Task) profile.Mode {
	_, mode, _ := r.startMode(proj, t)
	return mode
}

// opsTask reports a task of mode ops whose start runs its target's run.
func (r Router) opsTask(proj profile.Project, t event.Task) bool {
	_, ok := r.Config.OpsMode(r.TaskMode(proj, t))
	return ok
}

// opsStarter reports a start the owner sent: the web app's, the /v2/
// API's, or the first message of a task the owner's web create-task
// created (event.NewTaskStartKey). An agent's or an ask's start (an
// agent's key) and Gordon's other starts (a chain step, a push task) are
// not, so they never start an ops run.
func opsStarter(c event.Command) bool {
	switch {
	case c.Key == event.NewTaskStartKey:
		return true
	case strings.HasPrefix(c.Key, event.AgentKeyPrefix), strings.HasPrefix(c.Key, event.SyntheticKeyPrefix):
		return false
	}
	return true
}

// opsIdentity marks id as its mode's ops run (run.Identity's flags), so
// it takes the ops run name.
func opsIdentity(id run.Identity, mode profile.Mode) run.Identity {
	id.Ops, id.AWSApply, id.AnsibleApply = mode == profile.ModeOps, mode == profile.ModeAWSApply,
		mode == profile.ModeAnsibleApply
	return id
}

// cmdSetMode makes the task's mode c.Mode: ops with c.OpsTarget, or
// back to do. Only the owner's web command does (Parse refuses it on
// any other row), on a do or an ops task, never while
// one of its runs is live, and ops only in a project the target covers.
// A set-mode action whose key ends with the command's, so every command
// is its own write and a redelivered one writes once; one naming the
// task's current mode acts too, so the owner's last choice wins (as
// cmdSetAgent).
func (r Router) cmdSetMode(fd *FamilyDecision, proj profile.Project, c event.Command, t event.Task, led Ledger) {
	om, known := r.Config.OpsTargetMode(profile.OpsTarget(c.OpsTarget))
	switch {
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case t.HasLabel(r.Config.Policy.DiscussLabel) || t.Mode != event.SetModeDo && t.Mode != event.SetModeOps:
		refuse(fd, ReasonModeNotSettable)
	case c.Mode == event.SetModeOps && (!known || !om.Covers(proj.Name)):
		refuse(fd, ReasonOpsNotCovered)
	case len(liveRuns(t, led)) > 0:
		refuse(fd, ReasonRunActive)
	default:
		a := action.New(action.SetMode, action.Task(t.ID), ModeValue(c.Mode, c.OpsTarget))
		a.Key += ":" + c.Key
		fd.Outcome, fd.Actions = Act, []action.Action{a}
	}
}

// opsValueSep separates a set-mode action's mode from its target.
const opsValueSep = ":"

// ModeValue is a set-mode action's value: the mode, and for ops its
// target after opsValueSep ("ops:aws").
func ModeValue(mode, target string) string {
	if target == "" {
		return mode
	}
	return mode + opsValueSep + target
}

// ParseModeValue splits a set-mode action's value into its mode and ops
// target ("" for none).
func ParseModeValue(v string) (mode, target string) {
	mode, target, _ = strings.Cut(v, opsValueSep)
	return mode, target
}
