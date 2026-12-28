package event

import (
	"fmt"
	"slices"
)

// The plan commands: the owner's approval of one exact revision of a
// task's plan, and the owner's choice to keep the draft for later. The
// ask Session proposes revisions through Gordon's MCP server
// (propose_plan); it never sends these.
const (
	// CommandApprovePlan approves revision Revision of the task's plan:
	// its title and brief adopted, its execution choices resolved and
	// stored, then the task started (one task) or its children created
	// as approved subtasks (children).
	CommandApprovePlan CommandName = "approve-plan"
	// CommandKeepPlan keeps revision Revision as an unapproved draft for
	// later: the task back in the backlog from waiting on the owner, the
	// revision still approvable.
	CommandKeepPlan CommandName = "keep-plan"
)

// PlanCommands are the plan commands: each takes a revision and nothing
// else, and only the owner sends them (never an agent, an ask or
// Gordon's own row: checkPlanOrigin).
var PlanCommands = []CommandName{CommandApprovePlan, CommandKeepPlan}

// validPlanCommand checks a plan command's revision, positive, and that
// it carries no other argument; a revision on any other command is
// refused.
func (c Command) validPlanCommand() error {
	plan := slices.Contains(PlanCommands, c.Name)
	switch {
	case !plan && c.Revision != 0:
		return fmt.Errorf("%w: only approve-plan and keep-plan take a revision", ErrMalformed)
	case !plan:
		return nil
	case c.Revision <= 0:
		return fmt.Errorf("%w: %s needs a positive plan revision", ErrMalformed, c.Name)
	case c.Agent != "" || c.Relation != nil || c.Text != "" || c.Subtask != nil || c.Flag != nil ||
		c.FixSuggestions != nil || c.Message != 0 || c.Chain != 0 || c.subtaskArgsSet() || c.Start:
		return fmt.Errorf("%w: %s takes only its revision", ErrMalformed, c.Name)
	}
	return nil
}

// checkPlanOrigin refuses a plan command from Gordon's own row or an
// agent's (an ask's included): planning may propose, never approve.
func checkPlanOrigin(c Command, synthetic, agent bool) error {
	if slices.Contains(PlanCommands, c.Name) && (synthetic || agent) {
		return fmt.Errorf("%w: only the owner approves or keeps a plan", ErrMalformed)
	}
	return nil
}
