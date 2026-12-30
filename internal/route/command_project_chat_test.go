package route_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// projectChatTask is sillage's chat task (Gordon id 5).
func projectChatTask() *event.Task {
	t := openTask(nil)
	t.Title, t.GordonOnly, t.Origin = "sillage chat", true, event.OriginProjectChat
	return t
}

// TestProjectChatAsk: an ask on a project's chat task is an ask on the
// project's Session marked as a chat, and it changes no status.
func TestProjectChatAsk(t *testing.T) {
	r := askRouter(&profile.AskSession{Name: "ask-sillage", Variant: "claude-sonnet", TurnTimeoutSeconds: 120})
	d, fd := decideCmd(t, r, event.Command{Name: event.CommandAsk, Text: "what is open?"},
		route.State{Task: projectChatTask()}, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	want := []string{"ask-session:kelos-session/kelos-agents/ask-sillage:5/" + cmdKey}
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Fatalf("actions %v, want %v", got, want)
	}
	var spec route.AskSpec
	if err := json.Unmarshal([]byte(fd.Actions[0].Detail), &spec); err != nil {
		t.Fatal(err)
	}
	wantSpec := route.AskSpec{Task: 5, Project: "sillage", Title: "sillage chat", Text: "what is open?",
		Variant: "claude-sonnet", TurnTimeoutSeconds: 120, Chat: true}
	if spec != wantSpec {
		t.Errorf("spec %+v, want %+v", spec, wantSpec)
	}
	if d.StatusChange != nil {
		t.Errorf("status change %+v, want none", *d.StatusChange)
	}
}

// TestProjectChatAskOff: an ask on the chat task of a project without an
// ask Session is refused ask-lane-off.
func TestProjectChatAskOff(t *testing.T) {
	_, fd := decideCmd(t, router(), event.Command{Name: event.CommandAsk, Text: "hi"},
		route.State{Task: projectChatTask()}, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonAskOff)
	if len(fd.Actions) != 0 {
		t.Fatalf("actions %+v, want none", fd.Actions)
	}
}

// TestProjectChatNotChatSpec: an ask on a task of the project that is no
// chat task carries no chat mark.
func TestProjectChatNotChatSpec(t *testing.T) {
	r := askRouter(&profile.AskSession{Name: "ask-sillage", Variant: "claude-sonnet"})
	_, fd := decideCmd(t, r, event.Command{Name: event.CommandAsk, Text: "why?"},
		route.State{Task: openTask(nil)}, replay.Ledger{})
	var spec route.AskSpec
	if len(fd.Actions) != 1 {
		t.Fatalf("actions %+v, want one", fd.Actions)
	}
	if err := json.Unmarshal([]byte(fd.Actions[0].Detail), &spec); err != nil {
		t.Fatal(err)
	}
	if spec.Chat {
		t.Errorf("spec %+v, want no chat mark", spec)
	}
}

// TestProjectChatRefusesEveryOtherCommand: on a project's chat task
// every command on a task but an ask and a restart-session
// (taskCommands, so a new command is covered too) is refused as project-chat-task, with no action and no
// status change, even with the project's ask Session.
func TestProjectChatRefusesEveryOtherCommand(t *testing.T) {
	r := askRouter(&profile.AskSession{Name: "ask-sillage", Variant: "claude-sonnet"})
	for _, c := range taskCommands(t) {
		if c.Name == event.CommandAsk || c.Name == event.CommandRestartSession {
			continue
		}
		t.Run(string(c.Name), func(t *testing.T) {
			c.Task = 5
			st := route.State{Task: projectChatTask()}
			d := r.DecideAuthenticated(cmd(t, c), st, replay.Ledger{})
			if slices.Contains(event.WebOnlyCommands, c.Name) {
				d = r.DecideAuthenticated(webCmd(t, c), st, replay.Ledger{})
			}
			if slices.Contains(event.GordonCommands, c.Name) {
				c.Key = "gordon-" + string(c.Name) + "-1"
				d = r.DecideAuthenticated(gordonCmd(t, c), st, replay.Ledger{})
			}
			if len(d.Families) != 1 {
				t.Fatalf("decision %+v, want one family", d)
			}
			expectFamily(t, d.Families[0], run.TaskCommand, route.Ignore, route.ReasonProjectChatTask)
			if len(d.Families[0].Actions) != 0 || d.StatusChange != nil || len(d.Requeue) != 0 || len(d.Reviews) != 0 {
				t.Fatalf("decision %+v, want nothing but the refusal", d)
			}
		})
	}
}
