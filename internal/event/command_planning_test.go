package event_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestPlanningCommandShape: a plan-now takes an optional text (an ask's
// bounds) and nothing else; a cancel-planning takes nothing; both take a
// key and a task.
func TestPlanningCommandShape(t *testing.T) {
	long := strings.Repeat("x", event.MaxAskText+1)
	yes := true
	for _, c := range []struct {
		name string
		cmd  event.Command
		want string
	}{
		{"plan-now", event.Command{Name: event.CommandPlanNow}, ""},
		{"plan-now with a text", event.Command{Name: event.CommandPlanNow, Text: "Keep the CLI in English."}, ""},
		{"cancel-planning", event.Command{Name: event.CommandCancelPlanning}, ""},
		{"plan-now with a blank text", event.Command{Name: event.CommandPlanNow, Text: " "}, "text is required"},
		{"plan-now with a long text", event.Command{Name: event.CommandPlanNow, Text: long},
			fmt.Sprintf("text is over %d bytes", event.MaxAskText)},
		{"plan-now with an agent", event.Command{Name: event.CommandPlanNow, Agent: "claude-opus"},
			"plan-now takes only its optional text"},
		{"plan-now with a revision", event.Command{Name: event.CommandPlanNow, Revision: 1},
			"only approve-plan and keep-plan take a revision"},
		{"plan-now with start", event.Command{Name: event.CommandPlanNow, Start: true},
			"plan-now takes only its optional text"},
		{"cancel-planning with a text", event.Command{Name: event.CommandCancelPlanning, Text: "stop"},
			"cancel-planning takes no argument"},
		{"cancel-planning with a fix-suggestions", event.Command{Name: event.CommandCancelPlanning, FixSuggestions: &yes},
			"cancel-planning takes no argument"},
		{"no key", event.Command{Name: event.CommandPlanNow, Key: "-"},
			"idempotency key must be 1 to 128 characters of A-Z a-z 0-9 . _ : ~ -"},
		{"no task", event.Command{Name: event.CommandCancelPlanning, Task: -1}, "task must be a positive task id"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.cmd.Key == "" {
				c.cmd.Key = "k"
			} else {
				c.cmd.Key = ""
			}
			if c.cmd.Task == 0 {
				c.cmd.Task = 5
			}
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

// TestPlanningCommandByRow: the owner's rows (the /v2/ API's and the web
// app's) send both planning commands, Gordon's own row only a created
// task's plan-now (event.PlanNowKey) or a moved task's re-plan
// (event.ReplanKeyPrefix), and an agent's (an ask's for the owner
// included) neither.
func TestPlanningCommandByRow(t *testing.T) {
	gordon := map[string]string{event.SyntheticHeader: "new-task"}
	agent := map[string]string{event.AgentCommandHeader: "mcp"}
	ask := map[string]string{event.AgentCommandHeader: "mcp", event.AskCommandHeader: "claude-opus"}
	for _, c := range []struct {
		row     string
		name    event.CommandName
		key     string
		headers map[string]string
		want    string
	}{
		{"owner's plan-now", event.CommandPlanNow, "k", nil, ""},
		{"web app's cancel", event.CommandCancelPlanning, "web-k", map[string]string{event.WebCommandHeader: "web"}, ""},
		{"Gordon's created task's plan-now", event.CommandPlanNow, event.PlanNowKey, gordon, ""},
		{"Gordon's re-plan", event.CommandPlanNow, event.ReplanKeyPrefix + "0123", gordon, ""},
		{"Gordon's other plan-now", event.CommandPlanNow, "gordon-k", gordon,
			"Gordon sends only a created or moved task's own plan-now"},
		{"Gordon's cancel", event.CommandCancelPlanning, event.PlanNowKey, gordon,
			"Gordon sends only a created or moved task's own plan-now"},
		{"Gordon's re-plan key on a cancel", event.CommandCancelPlanning, event.ReplanKeyPrefix + "0123", gordon,
			"Gordon sends only a created or moved task's own plan-now"},
		{"agent's re-plan key", event.CommandPlanNow, event.ReplanKeyPrefix + "0123", agent,
			"only the owner asks for a plan or cancels its planning"},
		{"agent's plan-now", event.CommandPlanNow, "mcp-k", agent, "only the owner asks for a plan or cancels its planning"},
		{"ask's cancel", event.CommandCancelPlanning, event.AskKeyPrefix + "k", ask,
			"only the owner asks for a plan or cancels its planning"},
	} {
		t.Run(c.row, func(t *testing.T) {
			body, err := json.Marshal(event.Command{Key: c.key, Task: 5, Name: c.name})
			if err != nil {
				t.Fatal(err)
			}
			ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: body, Headers: c.headers})
			switch {
			case c.want == "" && (err != nil || ev.Command.Name != c.name):
				t.Fatalf("event %+v, %v; want the command", ev.Command, err)
			case c.want != "" && (!errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("error %v, want %q", err, c.want)
			}
		})
	}
}

// TestPlanningCommandsAreOwnersAlone: the /v2/ API and the web app take
// the planning commands, and no agent, ask or Gordon list holds them.
func TestPlanningCommandsAreOwnersAlone(t *testing.T) {
	for _, name := range event.PlanningCommands {
		if err := event.AdmitClientCommand(event.Command{Key: "k", Task: 5, Name: name}); err != nil {
			t.Errorf("%s refused by the API: %v", name, err)
		}
		if !slices.Contains(event.WebCommands, name) {
			t.Errorf("%s is no web command", name)
		}
		for _, list := range [][]event.CommandName{event.AskOwnerCommands, event.AgentCommands,
			event.AgentSharedCommands, event.GordonCommands} {
			if slices.Contains(list, name) {
				t.Errorf("%s is in %v: only the owner sends it", name, list)
			}
		}
	}
}

// TestCreateTaskPlanNow: a plan-now task is a do task that sends its own
// planning request: refused with send, with ask_first and with another
// mode (an agent's create-task takes none: TestCreateTaskOriginByRow).
func TestCreateTaskPlanNow(t *testing.T) {
	for _, c := range []struct {
		name string
		edit func(*event.CommandNewTask)
		want string
	}{
		{"plain", func(*event.CommandNewTask) {}, ""},
		{"mode do", func(n *event.CommandNewTask) { n.Mode = event.NewTaskDo }, ""},
		{"send", func(n *event.CommandNewTask) { n.Send = true },
			"a plan-now task sends its own planning request: it takes neither send nor ask_first"},
		{"ask first", func(n *event.CommandNewTask) { n.AskFirst = true },
			"a plan-now task sends its own planning request: it takes neither send nor ask_first"},
		{"mode ask", func(n *event.CommandNewTask) { n.Mode = event.NewTaskAsk }, `a plan-now task is a do task: mode "ask"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			nt := event.CommandNewTask{Title: "Italian", PlanNow: true}
			c.edit(&nt)
			err := event.Command{Key: "k", Name: event.CommandCreateTask, Project: "gordon", NewTask: &nt}.Validate()
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case c.want != "" && (!errors.Is(err, event.ErrMalformed) || event.Reason(err) != c.want):
				t.Fatalf("error %v, want %q", err, c.want)
			}
		})
	}
}
