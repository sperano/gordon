package route_test

import (
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

func chatDelivery(t *testing.T) event.Delivery {
	t.Helper()
	raw, err := json.Marshal(event.Command{Key: "web-chat-1", Name: event.CommandChat, Text: "what changed?"})
	if err != nil {
		t.Fatal(err)
	}
	return event.Delivery{Source: event.SourceCommand, Body: raw}
}

func TestGlobalChatCommand(t *testing.T) {
	r := router()
	r.Config.GlobalSession = &profile.GlobalSession{AskSession: profile.AskSession{Name: "global-chat", Variant: "claude-opus", TurnTimeoutSeconds: 90}}
	d := r.DecideAuthenticated(chatDelivery(t), route.State{}, replay.Ledger{})
	if d.Outcome != route.Act || d.DeliveryKey != "command/global/web-chat-1" || len(d.Families) != 1 {
		t.Fatalf("decision %+v, want one acted global command", d)
	}
	fd := d.Families[0]
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if len(fd.Actions) != 1 {
		t.Fatalf("actions %+v, want one", fd.Actions)
	}
	a := fd.Actions[0]
	if a.Kind != action.ChatSession || a.Target != "kelos-session/kelos-agents/global-chat" ||
		a.Value != "web-chat-1" {
		t.Fatalf("action %+v, want global Session chat", a)
	}
	var spec route.ChatSpec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil {
		t.Fatal(err)
	}
	if spec.Text != "what changed?" || spec.Variant != "claude-opus" || spec.TurnTimeoutSeconds != 90 {
		t.Errorf("spec %+v, want fixed message, variant and timeout", spec)
	}
}

func TestGlobalChatCommandOff(t *testing.T) {
	d := router().DecideAuthenticated(chatDelivery(t), route.State{}, replay.Ledger{})
	if d.Outcome != route.Ignore || len(d.Families) != 1 || d.Families[0].Reason != route.ReasonGlobalChatOff ||
		len(d.Families[0].Actions) != 0 {
		t.Fatalf("decision %+v, want global-chat-off refusal", d)
	}
}

// globalTask is the global chat task (Gordon id and task key 1000004),
// of the reserved project no configuration names.
func globalTask() *event.Task {
	return &event.Task{ID: 1000004, GordonID: 1000004, GordonOnly: true, Title: "Global chat",
		Origin: event.OriginGlobalChat}
}

// TestGlobalTaskAsk: an ask on the global chat task is a chat on the
// global Session naming the task, valued by the task and the command's
// key, and it changes no status.
func TestGlobalTaskAsk(t *testing.T) {
	r := router()
	r.Config.GlobalSession = &profile.GlobalSession{AskSession: profile.AskSession{Name: "global-chat", Variant: "claude-opus", TurnTimeoutSeconds: 90}}
	d, fd := decideCmd(t, r, event.Command{Name: event.CommandAsk, Task: 1000004, Text: "what changed?"},
		route.State{Task: globalTask()}, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if len(fd.Actions) != 1 {
		t.Fatalf("actions %+v, want one", fd.Actions)
	}
	a := fd.Actions[0]
	if a.Kind != action.ChatSession || a.Target != "kelos-session/kelos-agents/global-chat" ||
		a.Value != "1000004/"+cmdKey {
		t.Fatalf("action %+v, want the global Session's chat valued 1000004/%s", a, cmdKey)
	}
	var spec route.ChatSpec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil {
		t.Fatal(err)
	}
	want := route.ChatSpec{Task: 1000004, Text: "what changed?", Variant: "claude-opus", TurnTimeoutSeconds: 90}
	if spec != want {
		t.Errorf("spec %+v, want %+v", spec, want)
	}
	if d.StatusChange != nil {
		t.Errorf("status change %+v, want none", *d.StatusChange)
	}
}

// TestGlobalTaskAskOff: without a global Session, an ask on the global
// chat task is refused as a chat is.
func TestGlobalTaskAskOff(t *testing.T) {
	_, fd := decideCmd(t, router(), event.Command{Name: event.CommandAsk, Task: 1000004, Text: "hi"},
		route.State{Task: globalTask()}, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonGlobalChatOff)
	if len(fd.Actions) != 0 {
		t.Fatalf("actions %+v, want none", fd.Actions)
	}
}

// TestGlobalTaskRefusesEveryOtherCommand: on the global chat task every
// command on a task but an ask (taskCommands, so a new command is
// covered too) is refused as global-task, with no action and no status
// change, even with a global Session.
func TestGlobalTaskRefusesEveryOtherCommand(t *testing.T) {
	r := router()
	r.Config.GlobalSession = &profile.GlobalSession{AskSession: profile.AskSession{Name: "global-chat", Variant: "claude-opus"}}
	commands := taskCommands(t)
	if len(commands) != len(event.CommandNames)-3 {
		t.Fatalf("%d task commands of %d, want every one but create-task, chat and cancel-build", len(commands), len(event.CommandNames))
	}
	for _, c := range commands {
		if c.Name == event.CommandAsk {
			continue
		}
		t.Run(string(c.Name), func(t *testing.T) {
			c.Task = 1000004
			st := route.State{Task: globalTask()}
			d := r.DecideAuthenticated(cmd(t, c), st, replay.Ledger{})
			if c.Name == event.CommandWake {
				// Gordon's own: only a synthetic command carries it.
				c.Key = "gordon-wake-1"
				d = r.DecideAuthenticated(gordonCmd(t, c), st, replay.Ledger{})
			}
			if len(d.Families) != 1 {
				t.Fatalf("decision %+v, want one family", d)
			}
			expectFamily(t, d.Families[0], run.TaskCommand, route.Ignore, route.ReasonGlobalTask)
			if len(d.Families[0].Actions) != 0 || d.StatusChange != nil || len(d.Requeue) != 0 || len(d.Reviews) != 0 {
				t.Fatalf("decision %+v, want nothing but the refusal", d)
			}
		})
	}
}
