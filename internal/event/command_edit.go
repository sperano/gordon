package event

import (
	"fmt"
	"reflect"
	"slices"
)

// CommandEdit changes typed fields of the task (Gordon MCP server's
// edit_task): its Edit, a patch whose omitted fields stay as they are.
// Only an agent sends it (AgentCommands).
const CommandEdit CommandName = "edit"

// The task priorities, lowest first: tasks.priority's values
// (store.Priorities). PriorityNone is an edit's value that clears the
// task's priority; a new task without one has none.
const (
	PriorityLow    = "low"
	PriorityNormal = "normal"
	PriorityHigh   = "high"
	PriorityUrgent = "urgent"
	PriorityNone   = "none"
)

// TaskPriorities are the priorities a task takes, lowest first.
var TaskPriorities = []string{PriorityLow, PriorityNormal, PriorityHigh, PriorityUrgent}

// EditPriorities are the priorities an edit gives: TaskPriorities, and
// PriorityNone, which clears it.
var EditPriorities = append(slices.Clone(TaskPriorities), PriorityNone)

// EditModes are the modes an edit gives the task: do, the one mode an
// agent gives a task (SubtaskModes); the label modes and ask are the
// owner's.
var EditModes = SubtaskModes

// CommandEditFields is an edit's patch: each field nil is left as it is.
// Title is never blank; Description is Markdown ("" empties it); Effort
// "" clears the task's effort (its agent's default applies); Priority is
// one of EditPriorities.
type CommandEditFields struct {
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Mode        *string `json:"mode,omitempty"`
	Agent       *string `json:"agent,omitempty"`
	Effort      *string `json:"effort,omitempty"`
	Priority    *string `json:"priority,omitempty"`
}

// Empty reports an edit that changes no field.
func (e CommandEditFields) Empty() bool { return e == CommandEditFields{} }

// RunFields reports an edit of a field a run takes when it starts (mode,
// agent, effort): refused while one is live or the task's pull request
// is open.
func (e CommandEditFields) RunFields() bool {
	return e.Mode != nil || e.Agent != nil || e.Effort != nil
}

// errBadPriority refuses a priority none of the allowed ones.
func errBadPriority(p string) error {
	return fmt.Errorf("%w: priority %q: a task takes one of %v", ErrMalformed, p, TaskPriorities)
}

// validEdit checks an edit: its key and task, a patch changing at least
// one field, each shaped as a create-task's, and no other argument but
// its author.
func (c Command) validEdit() error {
	bare := Command{Key: c.Key, Task: c.Task, Name: c.Name, Edit: c.Edit, Author: c.Author}
	switch {
	case !validKey(c.Key):
		return errBadKey()
	case c.Task <= 0:
		return fmt.Errorf("%w: task must be a positive task id", ErrMalformed)
	case !reflect.DeepEqual(c, bare):
		return fmt.Errorf("%w: edit takes only its fields", ErrMalformed)
	case c.Edit == nil || c.Edit.Empty():
		return fmt.Errorf("%w: edit changes at least one field", ErrMalformed)
	}
	return c.Edit.valid()
}

// valid checks each field the edit sets.
func (e CommandEditFields) valid() error {
	if e.Title != nil {
		if err := checkText("title", *e.Title, MaxSubtaskTitle, true); err != nil {
			return err
		}
	}
	if e.Description != nil {
		if err := CheckDescription(*e.Description); err != nil {
			return err
		}
	}
	switch {
	case e.Mode != nil && !slices.Contains(EditModes, *e.Mode):
		return fmt.Errorf("%w: mode %q: an edit gives one of %v", ErrMalformed, *e.Mode, EditModes)
	case e.Agent != nil && *e.Agent == "":
		return fmt.Errorf("%w: agent must be 1 to %d characters of A-Z a-z 0-9 . _ -", ErrMalformed, MaxAgentLength)
	case e.Priority != nil && !slices.Contains(EditPriorities, *e.Priority):
		return fmt.Errorf("%w: priority %q: an edit gives one of %v", ErrMalformed, *e.Priority, EditPriorities)
	}
	return CommandNewTask{Agent: deref(e.Agent), Effort: deref(e.Effort)}.validFields()
}

// deref is *p, "" for nil.
func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
