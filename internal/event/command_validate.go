package event

import (
	"fmt"
	"slices"
)

// validKey reports a key of 1 to MaxCommandKeyLength of commandKey's
// characters.
func validKey(key string) bool { return ValidCommandKey(key, MaxCommandKeyLength) }

// errBadKey refuses a key validKey refuses.
func errBadKey() error {
	return fmt.Errorf("%w: idempotency key must be 1 to %d characters of A-Z a-z 0-9 . _ : ~ -",
		ErrMalformed, MaxCommandKeyLength)
}

// Validate reports why c is not a command the router can route, nil when
// it is one. The router still checks it against the fresh state.
func (c Command) Validate() error {
	if err := c.validAuthor(); err != nil {
		return err
	}
	if c.Name == CommandSetResources || c.Resources != nil {
		if err := c.validResources(); err != nil {
			return err
		}
	}
	if c.Name == CommandSetAccount || c.Account != nil {
		if err := c.validAccount(); err != nil {
			return err
		}
	}
	if err := c.validPlanCommand(); err != nil {
		return err
	}
	if planning, err := c.validPlanningCommand(); planning {
		if err == nil && c.PlanRequest != "" {
			return fmt.Errorf("%w: only plan-run takes a plan request", ErrMalformed)
		}
		return err
	}
	if planRun, err := c.validPlanRun(); planRun {
		return err
	}
	return c.validNamed()
}

// validNamed checks the commands with their own validation, then the
// arguments a task command may take.
func (c Command) validNamed() error {
	if c.Start && c.Name != CommandApproveSubtasks {
		return fmt.Errorf("%w: only approve-subtasks takes start", ErrMalformed)
	}
	if c.Name == CommandCreateTask {
		return c.validCreateTask()
	}
	if c.Name == CommandEdit {
		return c.validEdit()
	}
	if c.Edit != nil {
		return fmt.Errorf("%w: only edit takes an edit", ErrMalformed)
	}
	if c.Build != "" && c.Name != CommandCancelBuild {
		return fmt.Errorf("%w: only cancel-build takes a build", ErrMalformed)
	}
	if c.Name == CommandCancelBuild {
		return c.validCancelBuild()
	}
	if c.Name == CommandMove {
		return c.validMove()
	}
	if c.Name == CommandSetMode {
		return c.validSetModeCommand()
	}
	if c.Mode != "" || c.OpsTarget != "" {
		return fmt.Errorf("%w: only set-mode takes a mode and an ops_target", ErrMalformed)
	}
	if err := c.validTaskCommand(); err != nil {
		return err
	}
	if c.subtaskArgsSet() && !slices.Contains(SubtaskCommands, c.Name) {
		return fmt.Errorf("%w: only the subtask commands take subtasks, proposals or a wake", ErrMalformed)
	}
	return c.validTaskArgs()
}

// validSetModeCommand checks set-mode's key and task, then its mode.
func (c Command) validSetModeCommand() error {
	if !validKey(c.Key) {
		return errBadKey()
	}
	if c.Task <= 0 {
		return fmt.Errorf("%w: task must be a positive task id", ErrMalformed)
	}
	return c.validSetMode()
}

// validTaskArgs checks a task command's key, task and name, and that it
// takes only the arguments its name allows.
func (c Command) validTaskArgs() error {
	switch {
	case !validKey(c.Key):
		return errBadKey()
	case c.Task <= 0:
		return fmt.Errorf("%w: task must be a positive task id", ErrMalformed)
	case !slices.Contains(CommandNames, c.Name):
		return fmt.Errorf("%w: unknown command %q", ErrMalformed, c.Name)
	case c.Chain != 0 && (c.Name != CommandStart || c.Chain < 0 || c.Chain == c.Task):
		return fmt.Errorf("%w: only start takes a chain, another positive task id", ErrMalformed)
	case c.Message != 0 && c.Name != CommandRetract:
		return fmt.Errorf("%w: only retract takes a message", ErrMalformed)
	case c.Message < 0:
		return fmt.Errorf("%w: message must be a positive Gordon message id", ErrMalformed)
	case c.Name == CommandSetFixSuggestions:
		return c.validFixSuggestions()
	case c.FixSuggestions != nil:
		return fmt.Errorf("%w: only set-fix-suggestions takes fix_suggestions", ErrMalformed)
	case slices.Contains(SubtaskCommands, c.Name):
		return c.validSubtaskCommand()
	case c.Name == CommandSetRelation:
		return c.validRelation()
	case c.Relation != nil:
		return fmt.Errorf("%w: only set-relation takes a relation", ErrMalformed)
	case slices.Contains(AgentCommands, c.Name):
		return c.validAgentCommand()
	case slices.Contains(OwnerMessageCommands, c.Name):
		return c.validMessage()
	case c.Text != "" || c.Subtask != nil || c.Flag != nil:
		return fmt.Errorf("%w: only ask, do, comment, create-subtask and set-flag take a text, a subtask or a flag",
			ErrMalformed)
	case c.Name == CommandSetAgent && c.Agent == "":
		return fmt.Errorf("%w: set-agent needs an agent", ErrMalformed)
	case c.Agent != "" && c.Name != CommandStart && c.Name != CommandSetAgent:
		return fmt.Errorf("%w: only start and set-agent take an agent", ErrMalformed)
	case c.Agent != "" && (len(c.Agent) > MaxAgentLength || !agentName.MatchString(c.Agent)):
		return fmt.Errorf("%w: agent must be 1 to %d characters of A-Z a-z 0-9 . _ -", ErrMalformed, MaxAgentLength)
	}
	return nil
}

// validAuthor checks a comment's author: an agent name, on a comment
// only.
func (c Command) validAuthor() error {
	switch {
	case c.Author == "":
		return nil
	case c.Name != CommandComment && c.Name != CommandEdit:
		return fmt.Errorf("%w: only comment and edit take an author", ErrMalformed)
	case len(c.Author) > MaxAgentLength || !agentName.MatchString(c.Author):
		return fmt.Errorf("%w: author must be 1 to %d characters of A-Z a-z 0-9 . _ -", ErrMalformed, MaxAgentLength)
	}
	return nil
}

func (c Command) validRelation() error {
	switch r := c.Relation; {
	case r == nil:
		return fmt.Errorf("%w: set-relation needs a relation", ErrMalformed)
	case c.Agent != "":
		return fmt.Errorf("%w: only start and set-agent take an agent", ErrMalformed)
	case c.Text != "" || c.Subtask != nil || c.Flag != nil:
		return fmt.Errorf("%w: set-relation takes only its relation", ErrMalformed)
	case r.Kind.ActionKind() == "":
		return fmt.Errorf("%w: unknown relation kind %q", ErrMalformed, r.Kind)
	case r.Other <= 0:
		return fmt.Errorf("%w: other_task must be a positive task id", ErrMalformed)
	case r.Other == c.Task:
		return fmt.Errorf("%w: a task cannot relate to itself", ErrMalformed)
	}
	return nil
}
