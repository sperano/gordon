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
	// as approved subtasks (children). Its PlanChoices replace a one-task
	// revision's choices.
	CommandApprovePlan CommandName = "approve-plan"
	// CommandKeepPlan keeps revision Revision as an unapproved draft for
	// later: the task back in the backlog from waiting on the owner, the
	// revision still approvable.
	CommandKeepPlan CommandName = "keep-plan"
)

// PlanCommands are the plan commands: each takes a revision (an
// approve-plan also its PlanChoices) and nothing else, and only the
// owner sends them (never an agent, an ask or Gordon's own row:
// checkPlanOrigin).
var PlanCommands = []CommandName{CommandApprovePlan, CommandKeepPlan}

// CommandPlanChoices are the execution choices an approve-plan sets in
// place of its revision's: each one given ("" gives none) replaces the
// revision's agent variant, effort, cores or memory choice name, and is
// checked against the trusted configuration as the revision's is. Only
// a one-task plan takes them.
type CommandPlanChoices struct {
	Agent  string `json:"agent,omitempty"`
	Effort string `json:"effort,omitempty"`
	Cores  string `json:"cores,omitempty"`
	Memory string `json:"memory,omitempty"`
}

// Any reports whether p gives at least one choice.
func (p *CommandPlanChoices) Any() bool {
	return p != nil && (p.Agent != "" || p.Effort != "" || p.Cores != "" || p.Memory != "")
}

// valid checks each choice p gives: an agent and an effort shaped as a
// create-task's, cores and memory as a set-resources'.
func (p CommandPlanChoices) valid() error {
	if err := (CommandNewTask{Agent: p.Agent, Effort: p.Effort}).validFields(); err != nil {
		return err
	}
	switch {
	case !validChoice(p.Cores):
		return fmt.Errorf("%w: cores must be empty or at most %d bytes of printable UTF-8", ErrMalformed, MaxChoiceLength)
	case !validChoice(p.Memory):
		return fmt.Errorf("%w: memory must be empty or at most %d bytes of printable UTF-8", ErrMalformed, MaxChoiceLength)
	}
	return nil
}

// validPlanCommand checks a plan command's revision, positive, its
// choices (approve-plan only), and that it carries no other argument; a
// revision on any other command is refused.
func (c Command) validPlanCommand() error {
	plan := slices.Contains(PlanCommands, c.Name)
	switch {
	case c.PlanChoices != nil && c.Name != CommandApprovePlan:
		return fmt.Errorf("%w: only approve-plan takes plan choices", ErrMalformed)
	case !plan && c.Revision != 0:
		return fmt.Errorf("%w: only approve-plan and keep-plan take a revision", ErrMalformed)
	case !plan:
		return nil
	case c.Revision <= 0:
		return fmt.Errorf("%w: %s needs a positive plan revision", ErrMalformed, c.Name)
	case c.Agent != "" || c.Relation != nil || c.Text != "" || c.Subtask != nil || c.Flag != nil ||
		c.FixSuggestions != nil || c.Message != 0 || c.Chain != 0 || c.subtaskArgsSet() || c.Start:
		return fmt.Errorf("%w: %s takes only its revision", ErrMalformed, c.Name)
	case c.PlanChoices != nil:
		return c.PlanChoices.valid()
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
