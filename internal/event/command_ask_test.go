package event_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// askHeaders are an ask's row's headers, its agent agent.
func askHeaders(agent string) map[string]string {
	return map[string]string{event.AgentCommandHeader: "mcp", event.AskCommandHeader: agent}
}

func commandBody(t *testing.T, c event.Command) []byte {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// TestAskRowNamesItsAgent: an ask's row of an owner's command, its go and
// no-go on proposals included, parses with the ask's agent; the owner's
// own row, the web app's, and an agent's own command name none.
func TestAskRowNamesItsAgent(t *testing.T) {
	closeCmd := event.Command{Key: "mcp-ask-close_task-r1", Task: 2080, Name: event.CommandClose}
	flag := event.Command{Key: "mcp-set_flag-r1", Task: 2080, Name: event.CommandSetFlag,
		Flag: &event.CommandFlag{Name: event.FlagLocal, Set: true}}
	web := event.Command{Key: "web-k", Task: 2080, Name: event.CommandClose}
	for _, c := range []struct {
		name    string
		cmd     event.Command
		headers map[string]string
		want    string
	}{
		{"ask's close", closeCmd, askHeaders("claude-opus"), "claude-opus"},
		{"agent's set-flag", flag, map[string]string{event.AgentCommandHeader: "mcp"}, ""},
		{"web app's close", web, map[string]string{event.WebCommandHeader: "close"}, ""},
		{"owner's close", event.Command{Key: "k", Task: 2080, Name: event.CommandClose}, nil, ""},
		{"ask's go", event.Command{Key: "mcp-ask-approve_subtasks-r1", Task: 2080, Name: event.CommandApproveSubtasks,
			Proposals: []int64{1}}, askHeaders("claude-opus"), "claude-opus"},
		{"ask's no-go", event.Command{Key: "mcp-ask-reject_subtasks-r1", Task: 2080, Name: event.CommandRejectSubtasks,
			Proposals: []int64{1}}, askHeaders("claude-opus"), "claude-opus"},
		{"owner's go", event.Command{Key: "k", Task: 2080, Name: event.CommandApproveSubtasks, Proposals: []int64{1}},
			nil, ""},
	} {
		ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Headers: c.headers, Body: commandBody(t, c.cmd)})
		if err != nil || ev.Ask != c.want {
			t.Errorf("%s: ask %q, %v; want %q", c.name, ev.Ask, err, c.want)
		}
	}
}

// TestAskRowRefusals: an ask's row must be an agent's, not Gordon's own,
// keyed as an ask's, name an agent, and carry an owner's command an ask
// sends (an ask message is none); and an agent's row without an ask
// carries no owner's command: a run's do is refused, a run's go or no-go on proposals, under its own key or an ask's, is
// refused, as is one on an ask's row under an agent's key or Gordon's.
func TestAskRowRefusals(t *testing.T) {
	ask := func(name event.CommandName) event.Command {
		return event.Command{Key: "mcp-ask-t-r1", Task: 2080, Name: name}
	}
	note := event.Command{Key: "mcp-ask-t-r1", Task: 2080, Name: event.CommandNote, Text: "n"}
	askMsg := event.Command{Key: "mcp-ask-t-r1", Task: 2080, Name: event.CommandAsk, Text: "why?"}
	runDo := event.Command{Key: "mcp-send_do-r1", Task: 2080, Name: event.CommandDo, Text: "go"}
	reject := event.Command{Key: "mcp-ask-t-r1", Task: 2080, Name: event.CommandRejectSubtasks, Proposals: []int64{1}}
	flag := event.Command{Key: "mcp-ask-t-r1", Task: 2080, Name: event.CommandSetFlag,
		Flag: &event.CommandFlag{Name: event.FlagLocal, Set: true}}
	synthetic := askHeaders("claude-opus")
	synthetic[event.SyntheticHeader] = "start"
	for _, c := range []struct {
		name    string
		cmd     event.Command
		headers map[string]string
		want    string
	}{
		{"ask header alone", ask(event.CommandClose), map[string]string{event.AskCommandHeader: "claude-opus"},
			"only an ask's agent row sends the owner's commands for it"},
		{"Gordon's own", ask(event.CommandClose), synthetic, "only an ask's agent row sends the owner's commands for it"},
		{"ask key on the web app's row", ask(event.CommandClose), map[string]string{event.WebCommandHeader: "close"},
			"only an ask's agent row sends the owner's commands for it"},
		{"ask key without its agent", ask(event.CommandClose), map[string]string{event.AgentCommandHeader: "mcp"},
			"an ask's command needs its agent and a key starting mcp-ask-"},
		{"agent key with an agent", event.Command{Key: "mcp-close-r1", Task: 2080, Name: event.CommandClose},
			askHeaders("claude-opus"), "an ask's command needs its agent and a key starting mcp-ask-"},
		{"no agent name", note, askHeaders("claude opus"), "ask agent must be 1 to 64 characters"},
		{"an agent's command", flag, askHeaders("claude-opus"), "set-flag is no owner's command an ask sends"},
		{"an ask's ask", askMsg, askHeaders("claude-opus"), "ask is no owner's command an ask sends"},
		{"a run's do", runDo, map[string]string{event.AgentCommandHeader: "mcp"}, "do is no agent command"},
		{"a run's go", event.Command{Key: "mcp-approve_subtasks-r1", Task: 2080, Name: event.CommandApproveSubtasks,
			Proposals: []int64{1}}, map[string]string{event.AgentCommandHeader: "mcp"},
			"only the owner decides an agent's proposals"},
		{"a run's no-go under an ask's key", reject, map[string]string{event.AgentCommandHeader: "mcp"},
			"only the owner decides an agent's proposals"},
		{"the ask's go under an agent's key", event.Command{Key: "mcp-approve_subtasks-r1", Task: 2080,
			Name: event.CommandApproveSubtasks, Proposals: []int64{1}}, askHeaders("claude-opus"),
			"only the owner decides an agent's proposals"},
		{"Gordon's own no-go", reject, synthetic, "only the owner decides an agent's proposals"},
		{"an agent's close", event.Command{Key: "mcp-close-r1", Task: 2080, Name: event.CommandClose},
			map[string]string{event.AgentCommandHeader: "mcp"}, "close is no agent command"},
	} {
		_, err := event.Parse(event.Delivery{Source: event.SourceCommand, Headers: c.headers, Body: commandBody(t, c.cmd)})
		if !errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", c.name, err, c.want)
		}
	}
}

// TestAskOwnerCommandsAreTheOwnersTaskCommands: each is a web app's
// command on a task, none an agent's own nor a message that starts an
// ask; the owner's go and no-go on proposals and the do and plan
// messages are among them.
func TestAskOwnerCommandsAreTheOwnersTaskCommands(t *testing.T) {
	for _, name := range slices.Concat(event.OwnerSubtaskCommands, []event.CommandName{event.CommandDo, event.CommandPlan}) {
		if !slices.Contains(event.AskOwnerCommands, name) {
			t.Errorf("%s is no ask's owner's command", name)
		}
	}
	never := slices.Concat(event.AgentTaskCommands(), event.MessageCommands,
		[]event.CommandName{event.CommandCreateTask, event.CommandCancelBuild})
	for _, name := range event.AskOwnerCommands {
		if !slices.Contains(event.WebCommands, name) || slices.Contains(never, name) {
			t.Errorf("%s: web command %v, refused set %v", name, slices.Contains(event.WebCommands, name),
				slices.Contains(never, name))
		}
	}
}

// TestValidAgent: 1 to 64 characters of A-Z a-z 0-9 . _ -.
func TestValidAgent(t *testing.T) {
	for agent, want := range map[string]bool{"claude-opus": true, "gpt_5.1": true, strings.Repeat("a", 64): true,
		"": false, "claude opus": false, "a/b": false, strings.Repeat("a", 65): false} {
		if got := event.ValidAgent(agent); got != want {
			t.Errorf("ValidAgent(%q) = %v, want %v", agent, got, want)
		}
	}
}
