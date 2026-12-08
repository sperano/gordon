package event_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestParseCommandFanOut: a fan-out carries its text like an ask; it is
// a web command, neither a word nor an agent command, and takes nothing
// but its text.
func TestParseCommandFanOut(t *testing.T) {
	ev, err := event.ParseCommand([]byte(`{"key":"k","task":5,"command":"fan-out","text":"which way?"}`))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Action != "fan-out" || ev.Command.Name != event.CommandFanOut || ev.Command.Text != "which way?" {
		t.Errorf("event %+v, want a fan-out", ev)
	}
	if slices.Contains(event.WordCommands, event.CommandFanOut) || slices.Contains(event.AgentCommands, event.CommandFanOut) ||
		!slices.Contains(event.WebCommands, event.CommandFanOut) {
		t.Errorf("fan-out in the wrong lists")
	}
	for name, c := range map[string]event.Command{
		"no text":    {Key: "k", Task: 5, Name: event.CommandFanOut},
		"with agent": {Key: "k", Task: 5, Name: event.CommandFanOut, Text: "x", Agent: "claude-opus"},
		"too long":   {Key: "k", Task: 5, Name: event.CommandFanOut, Text: strings.Repeat("a", event.MaxAskText+1)},
	} {
		if err := c.Validate(); err == nil {
			t.Errorf("%s: valid, want refused", name)
		}
	}
	err = event.Command{Key: "k", Task: 5, Name: event.CommandFanOut, Text: "x", Agent: "a"}.Validate()
	if err == nil || !strings.Contains(err.Error(), "fan-out takes only its text") {
		t.Errorf("Validate = %v, want fan-out takes only its text", err)
	}
}
