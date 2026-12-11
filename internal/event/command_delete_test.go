package event_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestParseCommandDelete(t *testing.T) {
	ev, err := event.ParseCommand([]byte(`{"key":"k-1","task":5,"command":"delete"}`))
	if err != nil {
		t.Fatal(err)
	}
	want := &event.Command{Key: "k-1", Task: 5, Name: event.CommandDelete}
	if !reflect.DeepEqual(ev.Command, want) {
		t.Errorf("command %+v, want %+v", ev.Command, want)
	}
	if ev.Kind != event.CommandTask || ev.DeliveryKey != "command/task/5/k-1" {
		t.Errorf("event kind %q, key %q", ev.Kind, ev.DeliveryKey)
	}
}

// TestDeleteIsTheOwnersOnly: the web app and the /v2/ API send it; no
// agent does, and no one-word comment.
func TestDeleteIsTheOwnersOnly(t *testing.T) {
	c := event.CommandDelete
	if !slices.Contains(event.WebCommands, c) || !slices.Contains(event.CommandNames, c) ||
		slices.Contains(event.AgentSharedCommands, c) || slices.Contains(event.AgentCommands, c) ||
		slices.Contains(event.WordCommands, c) {
		t.Errorf("delete: web %v, shared %v, agent %v, word %v", event.WebCommands, event.AgentSharedCommands,
			event.AgentCommands, event.WordCommands)
	}
}

// TestValidateDeleteTakesNoArgument: a delete takes its task alone.
func TestValidateDeleteTakesNoArgument(t *testing.T) {
	ok := event.Command{Key: "k", Task: 5, Name: event.CommandDelete}
	if err := ok.Validate(); err != nil {
		t.Fatalf("delete: %v", err)
	}
	for name, c := range map[string]event.Command{
		"a project": {Key: "k", Task: 5, Name: event.CommandDelete, Project: "dummy"},
		"an agent":  {Key: "k", Task: 5, Name: event.CommandDelete, Agent: "claude-opus"},
		"a text":    {Key: "k", Task: 5, Name: event.CommandDelete, Text: "why"},
		"no task":   {Key: "k", Name: event.CommandDelete},
	} {
		if err := c.Validate(); !errors.Is(err, event.ErrMalformed) {
			t.Errorf("delete with %s: %v, want malformed", name, err)
		}
	}
}
