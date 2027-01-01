package event_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestParseCommandMove(t *testing.T) {
	ev, err := event.ParseCommand([]byte(`{"key":"k-1","task":5,"command":"move","project":"dummy"}`))
	if err != nil {
		t.Fatal(err)
	}
	want := &event.Command{Key: "k-1", Task: 5, Name: event.CommandMove, Project: "dummy"}
	if !reflect.DeepEqual(ev.Command, want) {
		t.Errorf("command %+v, want %+v", ev.Command, want)
	}
	if ev.Kind != event.CommandTask || ev.DeliveryKey != "command/task/5/k-1" || ev.OnTask.Task.ID != 5 {
		t.Errorf("event kind %q, key %q, task %d", ev.Kind, ev.DeliveryKey, ev.OnTask.Task.ID)
	}
}

// TestMoveIsSharedWithAgents: the web app and the /v2/ API send it, an
// agent sends it too (not as one of its own commands, which the /v2/ API
// refuses), and a one-word comment cannot (it takes a project).
func TestMoveIsSharedWithAgents(t *testing.T) {
	c := event.CommandMove
	if !slices.Contains(event.WebCommands, c) || !slices.Contains(event.AgentSharedCommands, c) ||
		slices.Contains(event.AgentCommands, c) || slices.Contains(event.WordCommands, c) ||
		!slices.Contains(event.CommandNames, c) {
		t.Errorf("move: web %v, shared %v, agent %v, word %v", event.WebCommands, event.AgentSharedCommands,
			event.AgentCommands, event.WordCommands)
	}
}

func TestValidateMove(t *testing.T) {
	move := func(edit func(*event.Command)) event.Command {
		c := event.Command{Key: "k", Task: 5, Name: event.CommandMove, Project: "dummy"}
		edit(&c)
		return c
	}
	on := true
	for _, tc := range []struct {
		name string
		c    event.Command
		want string
	}{
		{"valid", move(func(*event.Command) {}), ""},
		{"longest project", move(func(c *event.Command) { c.Project = strings.Repeat("p", event.MaxProjectNameLength) }), ""},
		{"no project", move(func(c *event.Command) { c.Project = "" }), "project must be 1 to 64"},
		{"long project", move(func(c *event.Command) { c.Project = strings.Repeat("p", event.MaxProjectNameLength+1) }), "project must be 1 to 64"},
		{"project with a slash", move(func(c *event.Command) { c.Project = "a/b" }), "project must be 1 to 64"},
		{"no key", move(func(c *event.Command) { c.Key = "" }), "idempotency key"},
		{"no task", move(func(c *event.Command) { c.Task = 0 }), "task must be a positive"},
		{"an agent", move(func(c *event.Command) { c.Agent = "claude" }), "move takes only its project"},
		{"a text", move(func(c *event.Command) { c.Text = "x" }), "move takes only its project"},
		{"a planning request", move(func(c *event.Command) { c.PlanRequest = "web-r1" }), ""},
		{"an invalid planning request", move(func(c *event.Command) { c.PlanRequest = "a b" }),
			"move's plan_request must be a planning request's key"},
		{"a new task", move(func(c *event.Command) { c.NewTask = &event.CommandNewTask{Title: "T"} }), "move takes only its project"},
		{"a relation", move(func(c *event.Command) {
			c.Relation = &event.CommandRelation{Kind: event.RelationRelated, Other: 6}
		}), "move takes only its project"},
		{"a flag", move(func(c *event.Command) { c.Flag = &event.CommandFlag{Name: event.FlagLocal} }), "move takes only its project"},
		{"fix suggestions", move(func(c *event.Command) { c.FixSuggestions = &on }), "move takes only its project"},
		{"a message", move(func(c *event.Command) { c.Message = 3 }), "move takes only its project"},
		{"a chain", move(func(c *event.Command) { c.Chain = 3 }), "move takes only its project"},
		{"a wake", move(func(c *event.Command) { c.Wake = 3 }), "move takes only its project"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.c.Validate()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Validate() = %v, want malformed %q", err, tc.want)
			}
		})
	}
}
