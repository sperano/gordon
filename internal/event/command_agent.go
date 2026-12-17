package event

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// CommandSubtask is a create-subtask's subtask: its title and its
// description's Markdown.
type CommandSubtask struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// FlagName is a task flag a set-flag command sets.
type FlagName string

// The flags: the task needs a local agent, the owner runs steps by hand
// once its pull request merged.
const (
	FlagLocal       FlagName = "local"
	FlagManualSteps FlagName = "manual_steps"
)

// FlagNames are the flags a set-flag command takes.
var FlagNames = []FlagName{FlagLocal, FlagManualSteps}

// CommandFlag is a set-flag's flag and the value it gets.
type CommandFlag struct {
	Name FlagName `json:"name"`
	Set  bool     `json:"set"`
}

// Bounds of an agent command's texts, in bytes: a comment or a subtask
// description lands in the transcript, a title on a card.
const (
	MaxCommentText     = 16 << 10
	MaxSubtaskTitle    = 250
	MaxSubtaskDescText = 16 << 10
	// MaxAskText bounds an ask's message, which the transcript keeps.
	MaxAskText = 16 << 10
)

// CommandRelation is a set-relation's relation: the task relates to Other
// as Kind says; Remove deletes the relation instead of adding it.
type CommandRelation struct {
	Kind   RelationKind `json:"kind"`
	Other  int64        `json:"other_task"`
	Remove bool         `json:"remove,omitempty"`
}

// validAgentCommand checks a comment, create-subtask or set-flag: its
// one argument, and none of the others.
func (c Command) validAgentCommand() error {
	var given int
	for _, set := range []bool{c.Text != "", c.Subtask != nil, c.Flag != nil, c.Agent != ""} {
		if set {
			given++
		}
	}
	switch {
	case given > 1 || c.Agent != "":
		return fmt.Errorf("%w: %s takes only its own argument", ErrMalformed, c.Name)
	case c.Name == CommandComment:
		return checkText("text", c.Text, MaxCommentText, true)
	case c.Name == CommandCreateSubtask && c.Subtask == nil:
		return fmt.Errorf("%w: create-subtask needs a subtask", ErrMalformed)
	case c.Name == CommandCreateSubtask:
		if err := checkText("title", c.Subtask.Title, MaxSubtaskTitle, true); err != nil {
			return err
		}
		return checkText("description", c.Subtask.Description, MaxSubtaskDescText, false)
	case c.Flag == nil:
		return fmt.Errorf("%w: set-flag needs a flag", ErrMalformed)
	case !slices.Contains(FlagNames, c.Flag.Name):
		return fmt.Errorf("%w: unknown flag %q", ErrMalformed, c.Flag.Name)
	}
	return nil
}

// validFixSuggestions checks a set-fix-suggestions: its value, and no
// other argument.
func (c Command) validFixSuggestions() error {
	switch {
	case c.FixSuggestions == nil:
		return fmt.Errorf("%w: set-fix-suggestions needs fix_suggestions", ErrMalformed)
	case c.Agent != "" || c.Text != "" || c.Subtask != nil || c.Flag != nil || c.Relation != nil:
		return fmt.Errorf("%w: set-fix-suggestions takes only fix_suggestions", ErrMalformed)
	}
	return nil
}

// validMessage checks an ask, a fan-out, a do, a plan or a note, the
// owner's message:
// its text, and no other argument.
func (c Command) validMessage() error {
	if c.Agent != "" || c.Subtask != nil || c.Flag != nil {
		return fmt.Errorf("%w: %s takes only its text", ErrMalformed, c.Name)
	}
	return checkText("text", c.Text, MaxAskText, true)
}

// CheckDescription refuses a task description over MaxSubtaskDescText
// bytes, or one that is not UTF-8 or holds a NUL, as a created task's;
// an empty one is fine.
func CheckDescription(s string) error {
	return checkText("description", s, MaxSubtaskDescText, false)
}

// CheckText refuses a required text named name as checkText does: an
// MCP tool whose argument becomes a command's text names its own
// argument in the refusal.
func CheckText(name, s string, max int) error {
	return checkText(name, s, max, true)
}

// checkText refuses a text over max bytes, one that is not UTF-8 or holds
// a NUL (PostgreSQL text refuses it), and an empty or blank one when it
// is required.
func checkText(name, s string, max int, required bool) error {
	switch {
	case required && strings.TrimSpace(s) == "":
		return fmt.Errorf("%w: %s is required", ErrMalformed, name)
	case len(s) > max:
		return fmt.Errorf("%w: %s is over %d bytes", ErrMalformed, name, max)
	case !utf8.ValidString(s) || strings.ContainsRune(s, 0):
		return fmt.Errorf("%w: %s must be UTF-8 text without NUL", ErrMalformed, name)
	}
	return nil
}
