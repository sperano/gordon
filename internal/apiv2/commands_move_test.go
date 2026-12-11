package apiv2

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestCommandMoveIsStored: the owner moves the task to another project
// through /v2/; without a project, or with a project on another command,
// the command is refused before it is stored.
func TestCommandMoveIsStored(t *testing.T) {
	f := &fakeTasks{}
	api := tasksAPI(t, f)
	if rec := postCommand(api, commandsPath, "k-move", `{"command":"move","project":"dummy"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status %d %s, want 202", rec.Code, rec.Body)
	}
	for body, want := range map[string]string{
		`{"command":"move"}`:                    "project must be 1 to 64",
		`{"command":"close","project":"dummy"}`: "only create-task and move take a project",
	} {
		rec := postCommand(api, commandsPath, "k-bad", body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: status %d %s, want 400 %s", body, rec.Code, rec.Body, want)
		}
	}
	if len(f.accepted) != 1 {
		t.Fatalf("%d stored, want 1", len(f.accepted))
	}
	var stored event.Command
	if err := json.Unmarshal(f.accepted[0].Body, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Name != event.CommandMove || stored.Project != "dummy" {
		t.Errorf("stored %+v, want move to dummy", stored)
	}
}
