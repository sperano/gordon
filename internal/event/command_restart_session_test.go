package event_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestRestartSessionIsTheOwnersOnly: the web app and the /v2/ API send
// it; no ask, no agent, and no one-word comment does.
func TestRestartSessionIsTheOwnersOnly(t *testing.T) {
	c := event.CommandRestartSession
	if !slices.Contains(event.WebCommands, c) || !slices.Contains(event.CommandNames, c) ||
		slices.Contains(event.AskOwnerCommands, c) || slices.Contains(event.AgentSharedCommands, c) ||
		slices.Contains(event.AgentCommands, c) || slices.Contains(event.WordCommands, c) {
		t.Errorf("restart-session: web %v, ask %v, shared %v, agent %v, word %v", event.WebCommands,
			event.AskOwnerCommands, event.AgentSharedCommands, event.AgentCommands, event.WordCommands)
	}
}
