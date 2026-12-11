package event_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestParseCommandSetResources(t *testing.T) {
	ev, err := event.ParseCommand([]byte(`{"key":"k-1","task":5,"command":"set-resources",` +
		`"resources":{"cores":"cores-8","memory":""}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := &event.Command{Key: "k-1", Task: 5, Name: event.CommandSetResources,
		Resources: &event.CommandResources{Cores: "cores-8"}}
	if !reflect.DeepEqual(ev.Command, want) {
		t.Errorf("command %+v, want %+v", ev.Command, want)
	}
}

// TestSetResourcesValidation: set-resources takes its resources and
// nothing else, each choice printable and bounded; no other command
// takes resources.
func TestSetResourcesValidation(t *testing.T) {
	res := func(cores, memory string) *event.CommandResources {
		return &event.CommandResources{Cores: cores, Memory: memory}
	}
	long := strings.Repeat("c", event.MaxChoiceLength)
	cases := []struct {
		name string
		c    event.Command
		want string
	}{
		{"both", event.Command{Resources: res("cores-8", "16Gi")}, ""},
		{"none", event.Command{Resources: res("", "")}, ""},
		{"longest", event.Command{Resources: res(long, "4 Gi")}, ""},
		{"multibyte at the byte bound", event.Command{Resources: res("", strings.Repeat("é", event.MaxChoiceLength/2))}, ""},
		{"no resources", event.Command{}, "malformed delivery: set-resources needs resources"},
		{"cores too long", event.Command{Resources: res(long+"c", "")},
			"malformed delivery: cores must be empty or at most 64 bytes of printable UTF-8"},
		{"multibyte past the byte bound", event.Command{Resources: res("", strings.Repeat("é", event.MaxChoiceLength/2+1))},
			"malformed delivery: memory must be empty or at most 64 bytes of printable UTF-8"},
		{"memory with a newline", event.Command{Resources: res("", "8\nGi")},
			"malformed delivery: memory must be empty or at most 64 bytes of printable UTF-8"},
		{"invalid UTF-8", event.Command{Resources: res("\xff", "")},
			"malformed delivery: cores must be empty or at most 64 bytes of printable UTF-8"},
		{"with an agent", event.Command{Resources: res("", ""), Agent: "claude-opus"},
			"malformed delivery: set-resources takes only its resources"},
		{"with a text", event.Command{Resources: res("", ""), Text: "x"},
			"malformed delivery: set-resources takes only its resources"},
		{"with a project", event.Command{Resources: res("", ""), Project: "dummy"},
			"malformed delivery: only create-task and move take a project, only create-task a new task"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd := c.c
			cmd.Key, cmd.Task, cmd.Name = "k", 5, event.CommandSetResources
			got := ""
			if err := cmd.Validate(); err != nil {
				got = err.Error()
			}
			if got != c.want {
				t.Errorf("Validate = %q, want %q", got, c.want)
			}
		})
	}
}

// TestOnlySetResourcesTakesResources: another command carrying
// resources, a move and a create-task included, is malformed.
func TestOnlySetResourcesTakesResources(t *testing.T) {
	res := &event.CommandResources{Cores: "cores-8"}
	for _, c := range []event.Command{
		{Key: "k", Task: 5, Name: event.CommandStart, Resources: res},
		{Key: "k", Task: 5, Name: event.CommandMove, Project: "dummy", Resources: res},
		{Key: "k", Name: event.CommandCreateTask, Project: "dummy", Resources: res},
	} {
		err := c.Validate()
		if err == nil || err.Error() != "malformed delivery: only set-resources takes resources" {
			t.Errorf("%s: Validate = %v, want only set-resources takes resources", c.Name, err)
		}
	}
}

// TestSetResourcesIsTheOwners: the web app and the /v2/ API send it, an
// agent never does, and a one-word comment cannot (it takes resources).
func TestSetResourcesIsTheOwners(t *testing.T) {
	c := event.CommandSetResources
	if !slices.Contains(event.WebCommands, c) || slices.Contains(event.AgentCommands, c) ||
		slices.Contains(event.WordCommands, c) || !slices.Contains(event.CommandNames, c) {
		t.Errorf("set-resources: web %v, agent %v, word %v", event.WebCommands, event.AgentCommands, event.WordCommands)
	}
}
