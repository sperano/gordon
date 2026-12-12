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
	r.Config.GlobalSession = &profile.AskSession{Name: "global-chat", Variant: "claude-opus", TurnTimeoutSeconds: 90}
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
