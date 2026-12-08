package apiv2

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestCommandSetFixSuggestionsIsStored: the owner turns the flag off and
// on through /v2/; without the value, or with it on another command, the
// command is refused before it is stored.
func TestCommandSetFixSuggestionsIsStored(t *testing.T) {
	f := &fakeTasks{}
	api := tasksAPI(t, f)
	for i, on := range []bool{false, true} {
		body := `{"command":"set-fix-suggestions","fix_suggestions":` + map[bool]string{false: "false", true: "true"}[on] + `}`
		key := []string{"k-off", "k-on"}[i]
		if rec := postCommand(api, commandsPath, key, body); rec.Code != http.StatusAccepted {
			t.Fatalf("status %d %s, want 202", rec.Code, rec.Body)
		}
		var stored event.Command
		if err := json.Unmarshal(f.accepted[i].Body, &stored); err != nil {
			t.Fatal(err)
		}
		if stored.Name != event.CommandSetFixSuggestions || stored.FixSuggestions == nil || *stored.FixSuggestions != on {
			t.Errorf("stored %+v, want set-fix-suggestions %v", stored, on)
		}
	}
	for _, body := range []string{`{"command":"set-fix-suggestions"}`,
		`{"command":"close","fix_suggestions":true}`} {
		if rec := postCommand(api, commandsPath, "k-bad", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d %s, want 400", body, rec.Code, rec.Body)
		}
	}
	if len(f.accepted) != 2 {
		t.Errorf("%d stored, want 2", len(f.accepted))
	}
}
