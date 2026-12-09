package event_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestParseCommandSetAgent(t *testing.T) {
	ev, err := event.ParseCommand([]byte(`{"key":"k-1","task":5,"command":"set-agent","agent":"claude-sonnet"}`))
	if err != nil {
		t.Fatal(err)
	}
	want := &event.Command{Key: "k-1", Task: 5, Name: event.CommandSetAgent, Agent: "claude-sonnet"}
	if !reflect.DeepEqual(ev.Command, want) {
		t.Errorf("command %+v, want %+v", ev.Command, want)
	}
}

// TestSetAgentIsTheOwners: the web app and the /v2/ API send it, an
// agent never does, and a one-word comment cannot (it takes an agent).
func TestSetAgentIsTheOwners(t *testing.T) {
	c := event.CommandSetAgent
	if !slices.Contains(event.WebCommands, c) || slices.Contains(event.AgentCommands, c) ||
		slices.Contains(event.WordCommands, c) {
		t.Errorf("set-agent: web %v, agent %v, word %v", event.WebCommands, event.AgentCommands, event.WordCommands)
	}
}
