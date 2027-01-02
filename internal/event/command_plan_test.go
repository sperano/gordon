package event_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestPlanCommandShape: a plan command takes a positive revision and
// nothing else; no other command takes a revision.
func TestPlanCommandShape(t *testing.T) {
	text := "why?"
	for _, c := range []struct {
		name string
		cmd  event.Command
		want string
	}{
		{"approve", event.Command{Name: event.CommandApprovePlan, Revision: 3}, ""},
		{"keep", event.Command{Name: event.CommandKeepPlan, Revision: 1}, ""},
		{"approve without a revision", event.Command{Name: event.CommandApprovePlan},
			"approve-plan needs a positive plan revision"},
		{"keep with a negative revision", event.Command{Name: event.CommandKeepPlan, Revision: -1},
			"keep-plan needs a positive plan revision"},
		{"approve with an agent", event.Command{Name: event.CommandApprovePlan, Revision: 3, Agent: "claude-opus"},
			"approve-plan takes only its revision"},
		{"keep with a text", event.Command{Name: event.CommandKeepPlan, Revision: 3, Text: text},
			"keep-plan takes only its revision"},
		{"approve with proposals", event.Command{Name: event.CommandApprovePlan, Revision: 3, Proposals: []int64{1}},
			"approve-plan takes only its revision"},
		{"a start with a revision", event.Command{Name: event.CommandStart, Revision: 3},
			"only approve-plan and keep-plan take a revision"},
		{"approve with every choice", event.Command{Name: event.CommandApprovePlan, Revision: 3,
			PlanChoices: &event.CommandPlanChoices{Agent: "claude-opus", Effort: "high", Cores: "cores-8", Memory: "16Gi"}}, ""},
		{"approve with no choice", event.Command{Name: event.CommandApprovePlan, Revision: 3,
			PlanChoices: &event.CommandPlanChoices{}}, ""},
		{"approve with a malformed agent", event.Command{Name: event.CommandApprovePlan, Revision: 3,
			PlanChoices: &event.CommandPlanChoices{Agent: "claude opus"}},
			"agent must be 1 to 64 characters of A-Z a-z 0-9 . _ -"},
		{"approve with a malformed effort", event.Command{Name: event.CommandApprovePlan, Revision: 3,
			PlanChoices: &event.CommandPlanChoices{Effort: "High"}}, "effort must be 1 to 32 characters of a-z 0-9 -"},
		{"approve with malformed cores", event.Command{Name: event.CommandApprovePlan, Revision: 3,
			PlanChoices: &event.CommandPlanChoices{Cores: "c\n"}},
			"cores must be empty or at most 64 bytes of printable UTF-8"},
		{"approve with malformed memory", event.Command{Name: event.CommandApprovePlan, Revision: 3,
			PlanChoices: &event.CommandPlanChoices{Memory: strings.Repeat("m", event.MaxChoiceLength+1)}},
			"memory must be empty or at most 64 bytes of printable UTF-8"},
		{"keep with choices", event.Command{Name: event.CommandKeepPlan, Revision: 3,
			PlanChoices: &event.CommandPlanChoices{Effort: "high"}}, "only approve-plan takes plan choices"},
		{"a start with choices", event.Command{Name: event.CommandStart,
			PlanChoices: &event.CommandPlanChoices{Effort: "high"}}, "only approve-plan takes plan choices"},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.cmd.Key, c.cmd.Task = "k", 5
			err := c.cmd.Validate()
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case c.want != "" && (!errors.Is(err, event.ErrMalformed) || event.Reason(err) != c.want):
				t.Fatalf("error %v, want %q", err, c.want)
			}
		})
	}
}

// TestPlanCommandByRow: only the owner approves or keeps a plan: the
// /v2/ API's row and the web app's are taken, Gordon's own row, an
// agent's and an ask's (which sends other commands for the owner) are
// refused.
func TestPlanCommandByRow(t *testing.T) {
	for _, name := range event.PlanCommands {
		for _, c := range []struct {
			row     string
			key     string
			headers map[string]string
			want    string
		}{
			{"owner's", "k", nil, ""},
			{"web app's", "web-k", map[string]string{event.WebCommandHeader: "web"}, ""},
			{"Gordon's", "gordon-k", map[string]string{event.SyntheticHeader: "start"},
				"only the owner approves or keeps a plan"},
			{"agent's", "mcp-k", map[string]string{event.AgentCommandHeader: "mcp"},
				"only the owner approves or keeps a plan"},
			{"ask's", event.AskKeyPrefix + "k", map[string]string{event.AgentCommandHeader: "mcp",
				event.AskCommandHeader: "claude-opus"}, "only the owner approves or keeps a plan"},
		} {
			t.Run(string(name)+" "+c.row, func(t *testing.T) {
				body, err := json.Marshal(event.Command{Key: c.key, Task: 5, Name: name, Revision: 2})
				if err != nil {
					t.Fatal(err)
				}
				ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: body, Headers: c.headers})
				switch {
				case c.want == "" && (err != nil || ev.Command.Revision != 2):
					t.Fatalf("event %+v, %v; want the revision kept", ev.Command, err)
				case c.want != "" && (!errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want)):
					t.Fatalf("error %v, want %q", err, c.want)
				}
			})
		}
	}
}

// TestPlanCommandsAreOwnersAlone: the /v2/ API takes the plan commands
// (they are no agent's nor web-only), and an ask cannot send them for
// the owner.
func TestPlanCommandsAreOwnersAlone(t *testing.T) {
	for _, name := range event.PlanCommands {
		if err := event.AdmitClientCommand(event.Command{Key: "k", Task: 5, Name: name, Revision: 1}); err != nil {
			t.Errorf("%s refused by the API: %v", name, err)
		}
		for _, list := range [][]event.CommandName{event.AskOwnerCommands, event.AgentCommands,
			event.AgentSharedCommands, event.GordonCommands} {
			for _, n := range list {
				if n == name {
					t.Errorf("%s is in %v: only the owner sends it", name, list)
				}
			}
		}
	}
}
