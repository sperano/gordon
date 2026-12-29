package event_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// sp is a pointer to s, an edit field's value.
func sp(s string) *string { return &s }

// edit is an agent's edit of task 5 setting e.
func edit(e event.CommandEditFields) event.Command {
	return event.Command{Key: "mcp-edit_task-r1", Task: 5, Name: event.CommandEdit, Edit: &e}
}

// TestEditValidate: an edit takes any of its fields, an author, and
// "" as an effort (cleared) or a description (emptied).
func TestEditValidate(t *testing.T) {
	for _, c := range []event.Command{
		edit(event.CommandEditFields{Title: sp("T")}),
		edit(event.CommandEditFields{Description: sp("")}),
		edit(event.CommandEditFields{Mode: sp("do")}),
		edit(event.CommandEditFields{Agent: sp("claude-opus")}),
		edit(event.CommandEditFields{Effort: sp("")}),
		edit(event.CommandEditFields{Effort: sp("xhigh")}),
		edit(event.CommandEditFields{Priority: sp("normal")}),
		edit(event.CommandEditFields{Priority: sp("urgent"), Title: sp("T"), Description: sp("d")}),
		func() event.Command {
			c := edit(event.CommandEditFields{Priority: sp("low")})
			c.Author = "workstation-claude"
			return c
		}(),
	} {
		if err := c.Validate(); err != nil {
			t.Errorf("%+v: %v", *c.Edit, err)
		}
	}
}

// TestEditValidateRefusals: an edit changing nothing, a blank or long
// title, a bad description, a mode other than do, an empty or bad agent,
// a bad effort or priority, another command's argument, and an edit on
// another command are malformed.
func TestEditValidateRefusals(t *testing.T) {
	withText := edit(event.CommandEditFields{Title: sp("T")})
	withText.Text = "x"
	noTask := edit(event.CommandEditFields{Title: sp("T")})
	noTask.Task = 0
	nilEdit := edit(event.CommandEditFields{})
	nilEdit.Edit = nil
	onComment := event.Command{Key: "mcp-post_comment-r1", Task: 5, Name: event.CommandComment, Text: "x",
		Edit: &event.CommandEditFields{Title: sp("T")}}
	for _, c := range []struct {
		name string
		c    event.Command
		want string
	}{
		{"no field", edit(event.CommandEditFields{}), "edit changes at least one field"},
		{"no edit", nilEdit, "edit changes at least one field"},
		{"blank title", edit(event.CommandEditFields{Title: sp(" ")}), "title is required"},
		{"long title", edit(event.CommandEditFields{Title: sp(strings.Repeat("t", event.MaxSubtaskTitle+1))}),
			"title is over 250 bytes"},
		{"description with NUL", edit(event.CommandEditFields{Description: sp("a\x00")}),
			"description must be UTF-8 text without NUL"},
		{"ops mode", edit(event.CommandEditFields{Mode: sp("ops")}), `mode "ops": an edit gives one of [do]`},
		{"empty agent", edit(event.CommandEditFields{Agent: sp("")}), "agent must be 1 to 64 characters"},
		{"bad agent", edit(event.CommandEditFields{Agent: sp("a b")}), "agent must be 1 to 64 characters"},
		{"bad effort", edit(event.CommandEditFields{Effort: sp("HIGH")}), "effort must be 1 to 32 characters"},
		{"bad priority", edit(event.CommandEditFields{Priority: sp("medium")}),
			`priority "medium": a task takes one of [low normal high urgent]`},
		{"none priority", edit(event.CommandEditFields{Priority: sp("none")}),
			`priority "none": a task takes one of [low normal high urgent]`},
		{"empty priority", edit(event.CommandEditFields{Priority: sp("")}),
			`priority "": a task takes one of [low normal high urgent]`},
		{"another argument", withText, "edit takes only its fields"},
		{"no task", noTask, "task must be a positive task id"},
		{"edit on a comment", onComment, "only edit takes an edit"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := c.c.Validate()
			if !errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("Validate() = %v, want ErrMalformed naming %q", err, c.want)
			}
		})
	}
}

// TestEditIsAnAgentCommand: only an agent sends an edit; the /v2/ API
// and the web app take none.
func TestEditIsAnAgentCommand(t *testing.T) {
	if !slices.Contains(event.AgentCommands, event.CommandEdit) || slices.Contains(event.WebCommands, event.CommandEdit) ||
		!slices.Contains(event.CommandNames, event.CommandEdit) {
		t.Errorf("edit: agent %v, web %v", event.AgentCommands, event.WebCommands)
	}
}

// TestEditRunFields: mode, agent and effort are a run's fields; title,
// description and priority are not.
func TestEditRunFields(t *testing.T) {
	for _, c := range []struct {
		e    event.CommandEditFields
		want bool
	}{
		{event.CommandEditFields{Mode: sp("do")}, true},
		{event.CommandEditFields{Agent: sp("a")}, true},
		{event.CommandEditFields{Effort: sp("")}, true},
		{event.CommandEditFields{Title: sp("T"), Description: sp("d"), Priority: sp("low")}, false},
	} {
		if got := c.e.RunFields(); got != c.want {
			t.Errorf("%+v: RunFields %v, want %v", c.e, got, c.want)
		}
	}
}

// TestNewTaskPriority: a create-task and a create-subtasks item take a
// task priority or none (which gives it normal); a value none of the
// scale's is malformed, "none" included.
func TestNewTaskPriority(t *testing.T) {
	create := func(p string) event.Command {
		return event.Command{Key: "mcp-create_task-0-r1", Name: event.CommandCreateTask, Project: "dummy",
			NewTask: &event.CommandNewTask{Title: "T", Priority: p}}
	}
	subtasks := func(p string) event.Command {
		return event.Command{Key: "mcp-create_subtasks-r1", Task: 5, Name: event.CommandCreateSubtasks,
			Subtasks: &event.CommandSubtasks{Items: []event.CommandNewSubtask{{Title: "T", Mode: "do", Priority: p}}}}
	}
	for _, p := range []string{"", "low", "normal", "high", "urgent"} {
		if err := create(p).Validate(); err != nil {
			t.Errorf("create-task priority %q: %v", p, err)
		}
		if err := subtasks(p).Validate(); err != nil {
			t.Errorf("create-subtasks priority %q: %v", p, err)
		}
	}
	want := `priority "none": a task takes one of [low normal high urgent]`
	for _, c := range []event.Command{create("none"), subtasks("none")} {
		if err := c.Validate(); !errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: Validate() = %v, want ErrMalformed naming %q", c.Name, err, want)
		}
	}
}
