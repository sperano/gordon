package event

import (
	"fmt"
	"slices"
)

// The planning commands: the owner's request for a plan from the task's
// project Session, and the owner's cancel of that request. A planning
// request is no run: its Session drafts a plan (propose_plan) and asks
// what it must, and only the owner's approval of a revision
// (approve-plan) starts any work.
const (
	// CommandPlanNow asks the project's Session for the task's plan, with
	// the owner's optional Text (an answer to its questions, or what to
	// change in the plan): a new planning request, which supersedes none
	// (the router refuses one while another is pending).
	CommandPlanNow CommandName = "plan-now"
	// CommandCancelPlanning supersedes the task's open planning request
	// (pending or answered): its late reply is archived as superseded,
	// and the task is kept as it is (back in the backlog when the
	// answered request had put it in waiting on the owner).
	CommandCancelPlanning CommandName = "cancel-planning"
)

// PlanningCommands are the planning commands: only the owner sends them
// (the web app, the /v2/ API), and Gordon its own plan-now of a task
// created with it (PlanNowKey) or moved by its planning Session
// (ReplanCommand); never an agent, an ask included
// (checkPlanningOrigin).
var PlanningCommands = []CommandName{CommandPlanNow, CommandCancelPlanning}

// PlanNowKey is the idempotency key of the plan-now a task created with
// it queues (CommandNewTask.PlanNow): one per task, as AskFirstKey is.
// Only Gordon queues it (the API refuses SyntheticKeyPrefix keys).
const PlanNowKey = SyntheticKeyPrefix + "plan-now"

// validPlanningCommand checks a planning command, reporting false for
// any other: its key and task, a plan-now's optional text (an ask's
// bounds), and no other argument.
func (c Command) validPlanningCommand() (bool, error) {
	if !slices.Contains(PlanningCommands, c.Name) {
		return false, nil
	}
	switch {
	case !validKey(c.Key):
		return true, errBadKey()
	case c.Task <= 0:
		return true, fmt.Errorf("%w: task must be a positive task id", ErrMalformed)
	case c.Agent != "" || c.Relation != nil || c.Subtask != nil || c.Flag != nil || c.FixSuggestions != nil ||
		c.Message != 0 || c.Chain != 0 || c.subtaskArgsSet() || c.Start || c.Resources != nil ||
		c.Account != nil || c.Mode != "" || c.OpsTarget != "" || c.Revision != 0 || c.Project != "" ||
		c.NewTask != nil || c.Build != "":
		return true, fmt.Errorf("%w: %s takes %s", ErrMalformed, c.Name, planningArgs[c.Name])
	case c.Name == CommandCancelPlanning && c.Text != "":
		return true, fmt.Errorf("%w: %s takes %s", ErrMalformed, c.Name, planningArgs[c.Name])
	case c.Text != "":
		return true, checkText("text", c.Text, MaxAskText, true)
	}
	return true, nil
}

// planningArgs names what each planning command takes, in its refusal.
var planningArgs = map[CommandName]string{CommandPlanNow: "only its optional text",
	CommandCancelPlanning: "no argument"}

// checkPlanningOrigin refuses a planning command from an agent's row (an
// ask's for the owner included: planning is the owner's to ask for), and
// Gordon's own row but its plan-now of a task created with it or moved
// by its planning Session (a re-plan).
func checkPlanningOrigin(c Command, synthetic, agent bool) error {
	switch {
	case !slices.Contains(PlanningCommands, c.Name):
		return nil
	case agent:
		return fmt.Errorf("%w: only the owner asks for a plan or cancels its planning", ErrMalformed)
	case synthetic && (c.Name != CommandPlanNow || c.Key != PlanNowKey && !IsReplanKey(c.Key)):
		return fmt.Errorf("%w: Gordon sends only a created or moved task's own plan-now", ErrMalformed)
	}
	return nil
}

// validPlanNow checks a plan-now task's fields: it sends its own first
// message (no send, no ask-first) and is a do task (no other mode).
func (n CommandNewTask) validPlanNow() error {
	switch {
	case !n.PlanNow:
		return nil
	case n.Send || n.AskFirst:
		return fmt.Errorf("%w: a plan-now task sends its own planning request: it takes neither send nor "+
			"ask_first", ErrMalformed)
	case n.Mode != "" && n.Mode != NewTaskDo:
		return fmt.Errorf("%w: a plan-now task is a %s task: mode %q", ErrMalformed, NewTaskDo, n.Mode)
	}
	return nil
}
