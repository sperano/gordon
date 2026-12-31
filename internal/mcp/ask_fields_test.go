package mcp

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// fieldCommandCases are the field tools that send a command, a call of
// each and the command it sends (its key and task aside).
var fieldCommandCases = []struct {
	tool, args string
	command    event.Command
}{
	{ToolSetAgent, `{"agent":"codex"}`, event.Command{Name: event.CommandSetAgent, Agent: "codex"}},
	{ToolSetFixSuggestions, `{"on":true}`, event.Command{Name: event.CommandSetFixSuggestions, FixSuggestions: new(true)}},
	{ToolSetFixSuggestions, `{"on":false}`, event.Command{Name: event.CommandSetFixSuggestions, FixSuggestions: new(false)}},
	{ToolSetResources, `{"cores":"cores-8","memory":"16Gi"}`, event.Command{Name: event.CommandSetResources,
		Resources: &event.CommandResources{Cores: "cores-8", Memory: "16Gi"}}},
	{ToolSetResources, `{"cores":"","memory":""}`, event.Command{Name: event.CommandSetResources,
		Resources: &event.CommandResources{}}},
	{ToolSetAccount, `{"account":"secondary"}`, event.Command{Name: event.CommandSetAccount, Account: new("secondary")}},
	{ToolSetAccount, `{"account":""}`, event.Command{Name: event.CommandSetAccount, Account: new("")}},
}

// withTaskID is args, a JSON object, with task_id id added.
func withTaskID(args, id string) string {
	if args == `{}` {
		return `{"task_id":` + id + `}`
	}
	return `{"task_id":` + id + `,` + strings.TrimPrefix(args, "{")
}

// TestFieldToolsSendTheOwnersCommand: each tool stores its owner's
// command on the asked task, keyed by the tool, recorded as the ask's
// agent's.
func TestFieldToolsSendTheOwnersCommand(t *testing.T) {
	for _, c := range fieldCommandCases {
		t.Run(c.tool+c.args, func(t *testing.T) {
			f, cmds := lifecycleFixture(t)
			a := accepted(t, f.call(c.tool, c.args))
			want := c.command
			want.Key, want.Task = "mcp-ask-"+c.tool+"-r1", ownTask
			if !reflect.DeepEqual(cmds.accepted, []event.Command{want}) || !reflect.DeepEqual(cmds.askers, []string{askAgent}) {
				t.Errorf("commands %+v by %v, want %+v by %s", cmds.accepted, cmds.askers, want, askAgent)
			}
			if a != (Accepted{TaskID: 7, RequestID: "r1", Note: acceptedNote}) {
				t.Errorf("answer %+v", a)
			}
		})
	}
}

// TestFieldToolsRefuseBadArguments: a missing argument (a resources call
// with one choice would clear the other), an agent or a choice the
// command refuses, and another tool's argument are refused before
// anything is stored.
func TestFieldToolsRefuseBadArguments(t *testing.T) {
	long := strings.Repeat("c", event.MaxChoiceLength+1)
	cases := []struct{ tool, args, want string }{
		{ToolSetAgent, `{}`, "agent is required"},
		{ToolSetAgent, `{"agent":""}`, "agent is required"},
		{ToolSetAgent, `{"agent":"claude opus"}`, "agent must be 1 to 64 characters of A-Z a-z 0-9 . _ -"},
		{ToolSetAgent, `{"agent":"codex","on":true}`, `invalid arguments: json: unknown field "on"`},
		{ToolSetFixSuggestions, `{}`, "on is required"},
		{ToolSetFixSuggestions, `{"on":"yes"}`, "invalid arguments: json: cannot unmarshal string into Go struct " +
			"field setFixSuggestionsArgs.on of type bool"},
		{ToolSetResources, `{"cores":"cores-8"}`, errResourcesBoth},
		{ToolSetResources, `{"memory":"16Gi"}`, errResourcesBoth},
		{ToolSetResources, `{"cores":"` + long + `","memory":""}`,
			"cores must be empty or at most 64 bytes of printable UTF-8"},
		{ToolSetResources, `{"cores":"","memory":"a\u0007"}`,
			"memory must be empty or at most 64 bytes of printable UTF-8"},
		{ToolSetResources, `{"cores":"","memory":"","agent":"codex"}`, `invalid arguments: json: unknown field "agent"`},
		{ToolSetAccount, `{}`, errAccountRequired},
		{ToolSetAccount, `{"account":"` + long + `"}`, "account must be empty or at most 64 bytes of printable UTF-8"},
		{ToolSetAccount, `{"account":"primary","cores":""}`, `invalid arguments: json: unknown field "cores"`},
	}
	for _, c := range cases {
		f, cmds := lifecycleFixture(t)
		a := f.rpc("tools/call", `{"name":"`+c.tool+`","arguments":`+c.args+`}`)
		if a.Error == nil || a.Error.Message != c.want {
			t.Errorf("%s(%s): %+v, want %q", c.tool, c.args, a.Error, c.want)
		}
		if len(cmds.accepted) != 0 {
			t.Errorf("%s(%s): commands %+v, want none", c.tool, c.args, cmds.accepted)
		}
	}
}

// TestFieldToolsReachAnyTask: each tool reaches any task, related to the asked one or
// not, and refuses a missing one as not found.
func TestFieldToolsReachAnyTask(t *testing.T) {
	for _, c := range fieldCommandCases {
		t.Run(c.tool+c.args, func(t *testing.T) {
			f, cmds := lifecycleFixture(t)
			checkReachesAnyTask(t, f, cmds, c.tool, func(id string) string { return withTaskID(c.args, id) }, c.command.Name)
		})
	}
}

// TestFieldToolsRefuseAnArchivedTask: every tool refuses an archived
// task at once, the asked one or a related one.
func TestFieldToolsRefuseAnArchivedTask(t *testing.T) {
	for _, c := range fieldCommandCases {
		f, cmds := lifecycleFixture(t)
		f.store.archived = map[int64]bool{7: true, 8: true}
		for _, tc := range []struct{ args, id string }{{c.args, "7"}, {withTaskID(c.args, "8"), "8"}} {
			want := "task " + tc.id + " is archived (read-only): Gordon refuses every command on it but a cancel " +
				"of a run still live and a go or no-go on its agent's subtasks that starts nothing (task-archived)"
			if got := f.callError(c.tool, tc.args); got != want {
				t.Errorf("%s task %s: %q, want %q", c.tool, tc.id, got, want)
			}
		}
		if len(cmds.accepted) != 0 {
			t.Errorf("%s: commands %+v, want none", c.tool, cmds.accepted)
		}
	}
}

// TestFieldToolsNeedAnAskNamingItsAgent: an ask token without its agent
// is refused by every tool; a run's task token does not reach them.
func TestFieldToolsNeedAnAskNamingItsAgent(t *testing.T) {
	f, cmds := withCommands(t)
	k := keyring(t)
	for _, c := range fieldCommandCases {
		f.token = askToken(t, ownTask)
		if got := f.callError(c.tool, c.args); got != errNotAsk {
			t.Errorf("%s, ask without agent: %q, want %q", c.tool, got, errNotAsk)
		}
		f.token = k.Mint(ownTask)
		if a := f.rpc("tools/call", `{"name":"`+c.tool+`","arguments":`+c.args+`}`); a.Error == nil ||
			a.Error.Message != "unknown tool: "+c.tool {
			t.Errorf("%s, task token: %+v, want unknown tool", c.tool, a)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
}

// TestFieldToolDefinitions: each command tool takes task_id and
// request_id, requires its own arguments, notes an archived task's
// refusal and ends with the owner's command note; set_agent names its
// refusals; set_account bounds the name as an account name.
func TestFieldToolDefinitions(t *testing.T) {
	required := map[string][]string{ToolSetAgent: {"agent"}, ToolSetFixSuggestions: {"on"},
		ToolSetResources: {"cores", "memory"}, ToolSetAccount: {"account"}}
	for name, want := range required {
		tl := toolNamed(askToolList, name)
		props := tl.InputSchema["properties"].(map[string]any)
		if props["task_id"] == nil || props["request_id"] == nil || len(props) != len(want)+2 {
			t.Errorf("%s: properties %v", name, props)
		}
		if got := tl.InputSchema["required"]; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: required %v, want %v", name, got, want)
		}
		if !strings.HasSuffix(tl.Description, archivedNote+ownerCommandNote) {
			t.Errorf("%s: description %q lacks the archived and owner's command notes", name, tl.Description)
		}
	}
	if d := toolNamed(askToolList, ToolSetAgent).Description; !strings.Contains(d, "Gordon refuses it on a done "+
		"task, one no agent may take, and while an agent run of the task is live") ||
		!strings.Contains(d, "an agent that is none of the configured ones is rejected") {
		t.Errorf("set_agent: description %q does not name its refusals", d)
	}
	account := toolNamed(askToolList, ToolSetAccount).InputSchema["properties"].(map[string]any)["account"].(map[string]any)
	if got := account["maxLength"]; got != 63 {
		t.Errorf("set_account: account maxLength %v, want 63", got)
	}
}
