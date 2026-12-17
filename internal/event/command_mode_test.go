package event_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestSetModeValidate: a set-mode takes do, or ops with a known target,
// and no other argument; no other command takes a mode or a target.
func TestSetModeValidate(t *testing.T) {
	set := func(mode, target string) event.Command {
		return event.Command{Key: "web-k", Task: 5, Name: event.CommandSetMode, Mode: mode, OpsTarget: target}
	}
	withAgent := set("do", "")
	withAgent.Agent = "claude-opus"
	cases := []struct {
		name string
		c    event.Command
		want string // "" for valid
	}{
		{"do", set("do", ""), ""},
		{"ops cluster", set("ops", "cluster"), ""},
		{"ops aws", set("ops", "aws"), ""},
		{"ops ansible", set("ops", "ansible"), ""},
		{"no mode", set("", ""), "set-mode takes a mode, one of [do ops]"},
		{"ask", set("ask", ""), "set-mode takes a mode, one of [do ops]"},
		{"retired mode", set("aws-apply", ""), "set-mode takes a mode, one of [do ops]"},
		{"ops without a target", set("ops", ""), "mode ops needs an ops_target, one of [cluster aws ansible]"},
		{"ops with an unknown target", set("ops", "prod"), "mode ops needs an ops_target"},
		{"do with a target", set("do", "aws"), "only mode ops takes an ops_target"},
		{"with an agent", withAgent, "set-mode takes only its mode and ops_target"},
		{"no task", event.Command{Key: "web-k", Name: event.CommandSetMode, Mode: "do"}, "task must be a positive task id"},
		{"bad key", event.Command{Key: "a b", Task: 5, Name: event.CommandSetMode, Mode: "do"}, "idempotency key"},
		{"mode on a start", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Mode: "ops"},
			"only set-mode takes a mode and an ops_target"},
		{"target on a start", event.Command{Key: "k", Task: 5, Name: event.CommandStart, OpsTarget: "aws"},
			"only set-mode takes a mode and an ops_target"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.c.Validate()
			switch {
			case c.want == "" && err != nil:
				t.Errorf("Validate() = %v, want nil", err)
			case c.want != "" && (!errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want)):
				t.Errorf("Validate() = %v, want ErrMalformed naming %q", err, c.want)
			}
		})
	}
}

// TestSetModeOnlyFromTheWebApp: Parse takes a set-mode, and a
// create-task of an ops task, only on the web app's row (its header, a
// web key, neither synthetic nor an agent's); a do create-task from an
// agent still parses.
func TestSetModeOnlyFromTheWebApp(t *testing.T) {
	setMode := func(key string) event.Command {
		return event.Command{Key: key, Task: 5, Name: event.CommandSetMode, Mode: "ops", OpsTarget: "cluster"}
	}
	create := func(key, mode, target string) event.Command {
		return event.Command{Key: key, Name: event.CommandCreateTask, Project: "gordon",
			NewTask: &event.CommandNewTask{Title: "t", Mode: mode, OpsTarget: target}}
	}
	web := map[string]string{event.WebCommandHeader: "set-mode"}
	agent := map[string]string{event.AgentCommandHeader: "agent"}
	ask := map[string]string{event.AgentCommandHeader: "agent", event.AskCommandHeader: "claude-opus"}
	webAndAgent := map[string]string{event.WebCommandHeader: "set-mode", event.AgentCommandHeader: "agent"}
	webAndGordon := map[string]string{event.WebCommandHeader: "set-mode", event.SyntheticHeader: "s"}
	cases := []struct {
		name    string
		c       event.Command
		headers map[string]string
		want    string // "" for parsed
	}{
		{"web", setMode("web-k"), web, ""},
		{"web ops create-task", create("web-k", "ops", "aws"), web, ""},
		{"agent's do create-task", create(event.AgentKeyPrefix+"k", "do", ""), agent, ""},
		{"no header", setMode("k"), nil, "only the owner's web command sends set-mode"},
		{"web header, other key", setMode("k"), web, "only the owner's web command sends set-mode"},
		{"agent's", setMode(event.AgentKeyPrefix + "k"), agent, "only the owner's web command sends set-mode"},
		{"ask's", setMode(event.AskKeyPrefix + "k"), ask, "only the owner's web command sends set-mode"},
		{"web and agent", setMode("web-k"), webAndAgent, "only the owner's web command sends set-mode"},
		{"web and Gordon's", setMode("web-k"), webAndGordon, "only the owner's web command sends set-mode"},
		{"agent's ops create-task", create(event.AgentKeyPrefix+"k", "ops", "aws"), agent,
			"only the owner's web command creates an ops task"},
		{"API ops create-task", create("k", "ops", "aws"), nil, "only the owner's web command creates an ops task"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw, err := json.Marshal(c.c)
			if err != nil {
				t.Fatal(err)
			}
			ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Headers: c.headers, Body: raw})
			switch {
			case c.want == "" && err != nil:
				t.Errorf("Parse() = %v, want it parsed", err)
			case c.want == "" && ev.Command.Name != c.c.Name:
				t.Errorf("parsed %+v, want %s", ev.Command, c.c.Name)
			case c.want != "" && (!errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want)):
				t.Errorf("Parse() = %v, want ErrMalformed naming %q", err, c.want)
			}
		})
	}
}

// TestSetModeIsWebOnly: set-mode is a web command and no agent's,
// ask's or Gordon's.
func TestSetModeIsWebOnly(t *testing.T) {
	if !slices.Contains(event.WebCommands, event.CommandSetMode) || !slices.Contains(event.WebOnlyCommands, event.CommandSetMode) {
		t.Fatal("set-mode is not a web-only command")
	}
	for name, list := range map[string][]event.CommandName{"agent": event.AgentTaskCommands(),
		"ask": event.AskOwnerCommands, "Gordon": event.GordonCommands} {
		if slices.Contains(list, event.CommandSetMode) {
			t.Errorf("set-mode is an %s command", name)
		}
	}
}

// TestSetModeRefusesOtherArguments: a set-mode carrying any argument
// but its mode and target is refused, each field on its own.
func TestSetModeRefusesOtherArguments(t *testing.T) {
	on := true
	cases := map[string]func(*event.Command){
		"agent":           func(c *event.Command) { c.Agent = "claude-opus" },
		"relation":        func(c *event.Command) { c.Relation = &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 7} },
		"text":            func(c *event.Command) { c.Text = "hi" },
		"subtask":         func(c *event.Command) { c.Subtask = &event.CommandSubtask{} },
		"flag":            func(c *event.Command) { c.Flag = &event.CommandFlag{} },
		"fix suggestions": func(c *event.Command) { c.FixSuggestions = &on },
		"comment":         func(c *event.Command) { c.Comment = 1 },
		"message":         func(c *event.Command) { c.Message = 1 },
		"chain":           func(c *event.Command) { c.Chain = 1 },
		"wake":            func(c *event.Command) { c.Wake = 1 },
		"project":         func(c *event.Command) { c.Project = "gordon" },
		"new task":        func(c *event.Command) { c.NewTask = &event.CommandNewTask{} },
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			c := event.Command{Key: "web-k", Task: 5, Name: event.CommandSetMode, Mode: "do"}
			set(&c)
			err := c.Validate()
			if !errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), "set-mode takes only its mode and ops_target") {
				t.Errorf("Validate() = %v, want ErrMalformed: set-mode takes only its mode and ops_target", err)
			}
		})
	}
}
