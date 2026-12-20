package apiv2

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestCommandSetAccountIsStored: the owner changes the task's account
// choice through /v2/, "" clearing it; without an account the command is
// refused before it is stored.
func TestCommandSetAccountIsStored(t *testing.T) {
	f := &fakeTasks{}
	api := tasksAPI(t, f)
	for _, c := range []struct{ key, body, want string }{
		{"k-acct", `{"command":"set-account","account":"secondary"}`, "secondary"},
		{"k-none", `{"command":"set-account","account":""}`, ""},
	} {
		if rec := postCommand(api, commandsPath, c.key, c.body); rec.Code != http.StatusAccepted {
			t.Fatalf("%s: status %d %s, want 202", c.key, rec.Code, rec.Body)
		}
	}
	rec := postCommand(api, commandsPath, "k-bad", `{"command":"set-account"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "set-account needs an account") {
		t.Errorf("no account: status %d %s, want 400 set-account needs an account", rec.Code, rec.Body)
	}
	if len(f.accepted) != 2 {
		t.Fatalf("%d stored, want 2", len(f.accepted))
	}
	for i, want := range []string{"secondary", ""} {
		var stored event.Command
		if err := json.Unmarshal(f.accepted[i].Body, &stored); err != nil {
			t.Fatal(err)
		}
		if stored.Name != event.CommandSetAccount || stored.Account == nil || *stored.Account != want {
			t.Errorf("stored %+v, want set-account %q", stored, want)
		}
	}
}
