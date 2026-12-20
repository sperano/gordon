package event

import (
	"fmt"
	"unicode"
	"unicode/utf8"
)

// MaxChoiceLength bounds a set-resources' choice name, as a label
// name is bounded.
const MaxChoiceLength = 64

// CommandResources are a set-resources' choices: each the name of a
// choice the trusted dispatch configuration lists (its core_choices and
// memory_choices keys), "" for none, when the task's runs take the
// configured default. Both are always sent: the command sets the row's two choices
// together, so the owner's last command is the row's whole choice.
type CommandResources struct {
	Cores  string `json:"cores"`
	Memory string `json:"memory"`
}

// validResources checks a set-resources: its resources, no other
// argument, and resources on no other command.
func (c Command) validResources() error {
	switch r := c.Resources; {
	case c.Name != CommandSetResources:
		return fmt.Errorf("%w: only set-resources takes resources", ErrMalformed)
	case r == nil:
		return fmt.Errorf("%w: set-resources needs resources", ErrMalformed)
	case c.Agent != "" || c.Relation != nil || c.Text != "" || c.Subtask != nil || c.Flag != nil ||
		c.FixSuggestions != nil || c.Message != 0 || c.Chain != 0 || c.subtaskArgsSet():
		return fmt.Errorf("%w: set-resources takes only its resources", ErrMalformed)
	case !validChoice(r.Cores):
		return fmt.Errorf("%w: cores must be empty or at most %d bytes of printable UTF-8", ErrMalformed, MaxChoiceLength)
	case !validChoice(r.Memory):
		return fmt.Errorf("%w: memory must be empty or at most %d bytes of printable UTF-8", ErrMalformed, MaxChoiceLength)
	}
	return nil
}

// validAccount checks a set-account: its account, no other argument, and
// an account on no other command.
func (c Command) validAccount() error {
	switch {
	case c.Name != CommandSetAccount:
		return fmt.Errorf("%w: only set-account takes an account", ErrMalformed)
	case c.Account == nil:
		return fmt.Errorf("%w: set-account needs an account", ErrMalformed)
	case c.Resources != nil || c.Agent != "" || c.Relation != nil || c.Text != "" || c.Subtask != nil || c.Flag != nil ||
		c.FixSuggestions != nil || c.Message != 0 || c.Chain != 0 || c.subtaskArgsSet():
		return fmt.Errorf("%w: set-account takes only its account", ErrMalformed)
	case !validChoice(*c.Account):
		return fmt.Errorf("%w: account must be empty or at most %d bytes of printable UTF-8", ErrMalformed, MaxChoiceLength)
	}
	return nil
}

// validChoice reports a choice name of at most MaxChoiceLength bytes of
// printable UTF-8 ("" names none). The router still checks it is a
// configured choice.
func validChoice(name string) bool {
	if len(name) > MaxChoiceLength || !utf8.ValidString(name) {
		return false
	}
	for _, r := range name {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}
