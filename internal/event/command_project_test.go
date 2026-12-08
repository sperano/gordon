package event_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func newTask(title, description string) *event.CommandSubtask {
	return &event.CommandSubtask{Title: title, Description: description}
}

func TestParseCommandCreateTask(t *testing.T) {
	body := `{"key":"web-k","task":0,"command":"create-task","project":"gordon","new_task":{"title":"T","description":"*d*"}}`
	ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: []byte(body)})
	if err != nil {
		t.Fatal(err)
	}
	want := event.Event{Source: event.SourceCommand, Kind: event.CommandProject, Action: "create-task",
		DeliveryKey: "command/project/gordon/web-k", RequestKey: "command/project/gordon/web-k",
		Command: &event.Command{Key: "web-k", Name: event.CommandCreateTask, Project: "gordon",
			NewTask: newTask("T", "*d*")}}
	if !reflect.DeepEqual(ev, want) {
		t.Errorf("event %+v, want %+v", ev, want)
	}
	if s := ev.Scope(); s != "" {
		t.Errorf("scope %q, want none: a command never waits behind a project", s)
	}
}

func TestCommandKind(t *testing.T) {
	for name, want := range map[event.CommandName]event.Kind{event.CommandCreateTask: event.CommandProject,
		event.CommandStart: event.CommandTask, event.CommandAsk: event.CommandTask} {
		if got := (event.Command{Name: name}).Kind(); got != want {
			t.Errorf("Kind of %s = %s, want %s", name, got, want)
		}
	}
}

func TestWebCommandsAreTheOwnersAndCreateTask(t *testing.T) {
	for _, c := range event.AgentCommands {
		if slices.Contains(event.WebCommands, c) {
			t.Errorf("WebCommands %v hold the agent command %s", event.WebCommands, c)
		}
	}
	for _, c := range event.CommandNames {
		if !slices.Contains(event.AgentCommands, c) && !slices.Contains(event.WebCommands, c) {
			t.Errorf("WebCommands %v lack the owner's command %s", event.WebCommands, c)
		}
	}
}

func TestCreateTaskValidate(t *testing.T) {
	create := func(edit func(*event.Command)) event.Command {
		c := event.Command{Key: "k", Name: event.CommandCreateTask, Project: "gordon", NewTask: newTask("T", "")}
		edit(&c)
		return c
	}
	cases := []struct {
		name string
		c    event.Command
		want string // "" for valid
	}{
		{"create", create(func(*event.Command) {}), ""},
		{"with a description", create(func(c *event.Command) { c.NewTask.Description = "d" }), ""},
		{"longest project", create(func(c *event.Command) { c.Project = strings.Repeat("p", event.MaxProjectNameLength) }), ""},
		{"long project", create(func(c *event.Command) { c.Project = strings.Repeat("p", event.MaxProjectNameLength+1) }), "project must be 1 to 64"},
		{"no project", create(func(c *event.Command) { c.Project = "" }), "project must be 1 to 64"},
		{"project with a slash", create(func(c *event.Command) { c.Project = "a/b" }), "project must be 1 to 64"},
		{"bad key", create(func(c *event.Command) { c.Key = "a b" }), "idempotency key"},
		{"on a task", create(func(c *event.Command) { c.Task = 5 }), "names a project, not a task"},
		{"no new task", create(func(c *event.Command) { c.NewTask = nil }), "needs a new task"},
		{"blank title", create(func(c *event.Command) { c.NewTask.Title = " " }), "title is required"},
		{"long title", create(func(c *event.Command) { c.NewTask.Title = strings.Repeat("t", event.MaxSubtaskTitle+1) }), "title is over"},
		{"long description", create(func(c *event.Command) {
			c.NewTask.Description = strings.Repeat("d", event.MaxSubtaskDescText+1)
		}), "description is over"},
		{"with an agent", create(func(c *event.Command) { c.Agent = "codex" }), "takes only its project and its new task"},
		{"with a text", create(func(c *event.Command) { c.Text = "x" }), "takes only its project and its new task"},
		{"with a chain", create(func(c *event.Command) { c.Chain = 9 }), "takes only its project and its new task"},
		{"project on a start", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Project: "gordon"},
			"only create-task takes a project and a new task"},
		{"new task on an ask", event.Command{Key: "k", Task: 5, Name: event.CommandAsk, Text: "x", NewTask: newTask("T", "")},
			"only create-task takes a project and a new task"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.c.Validate()
			switch {
			case c.want == "" && err != nil:
				t.Errorf("Validate() = %v, want nil", err)
			case c.want != "" && (!errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want)):
				t.Errorf("Validate() = %v, want ErrMalformed naming %q", err, c.want)
			}
		})
	}
}
