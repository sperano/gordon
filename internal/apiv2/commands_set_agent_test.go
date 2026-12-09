package apiv2

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestCommandSetAgentIsStored: the owner changes the task's agent
// through /v2/; without an agent the command is refused before it is
// stored.
func TestCommandSetAgentIsStored(t *testing.T) {
	f := &fakeTasks{}
	api := tasksAPI(t, f)
	if rec := postCommand(api, commandsPath, "k-agent", `{"command":"set-agent","agent":"claude-sonnet"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status %d %s, want 202", rec.Code, rec.Body)
	}
	rec := postCommand(api, commandsPath, "k-bad", `{"command":"set-agent"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "set-agent needs an agent") {
		t.Errorf("no agent: status %d %s, want 400 set-agent needs an agent", rec.Code, rec.Body)
	}
	if len(f.accepted) != 1 {
		t.Fatalf("%d stored, want 1", len(f.accepted))
	}
	var stored event.Command
	if err := json.Unmarshal(f.accepted[0].Body, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Name != event.CommandSetAgent || stored.Agent != "claude-sonnet" {
		t.Errorf("stored %+v, want set-agent claude-sonnet", stored)
	}
}
