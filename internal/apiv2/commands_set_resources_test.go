package apiv2

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestCommandSetResourcesIsStored: the owner changes the task's cores
// and memory choices through /v2/; without resources the command is
// refused before it is stored.
func TestCommandSetResourcesIsStored(t *testing.T) {
	f := &fakeTasks{}
	api := tasksAPI(t, f)
	body := `{"command":"set-resources","resources":{"cores":"cores-8","memory":""}}`
	if rec := postCommand(api, commandsPath, "k-res", body); rec.Code != http.StatusAccepted {
		t.Fatalf("status %d %s, want 202", rec.Code, rec.Body)
	}
	rec := postCommand(api, commandsPath, "k-bad", `{"command":"set-resources"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "set-resources needs resources") {
		t.Errorf("no resources: status %d %s, want 400 set-resources needs resources", rec.Code, rec.Body)
	}
	if len(f.accepted) != 1 {
		t.Fatalf("%d stored, want 1", len(f.accepted))
	}
	var stored event.Command
	if err := json.Unmarshal(f.accepted[0].Body, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Name != event.CommandSetResources || stored.Resources == nil ||
		*stored.Resources != (event.CommandResources{Cores: "cores-8"}) {
		t.Errorf("stored %+v, want set-resources cores-8 and none", stored)
	}
}
