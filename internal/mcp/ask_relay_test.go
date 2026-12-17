package mcp

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// relayCases are the relay tools (send_do, the one left since the plan
// mode's send_plan went), a call of each and the command it sends (its
// key and task aside).
var relayCases = []struct {
	tool, args string
	command    event.Command
}{
	{ToolSendDo, `{"instruction":"Go ahead: open the PR as planned."}`,
		event.Command{Name: event.CommandDo, Text: "Go ahead: open the PR as planned."}},
}

// TestRelayToolsSendTheOwnersMessage: each tool stores the owner's do
// message on the asked task, its text the instruction, keyed by the
// tool and recorded as the ask's agent's.
func TestRelayToolsSendTheOwnersMessage(t *testing.T) {
	for _, c := range relayCases {
		t.Run(c.tool, func(t *testing.T) {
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

// TestRelayToolsRefuseBadArguments: a missing, blank or oversized
// instruction (the web app's message bound), and the web app's text
// argument, are refused before anything is stored.
func TestRelayToolsRefuseBadArguments(t *testing.T) {
	longest := strings.Repeat("i", event.MaxAskText)
	long := longest + "i"
	for _, tool := range []string{ToolSendDo} {
		cases := []struct{ args, want string }{
			{`{}`, "instruction is required"},
			{`{"instruction":" \n"}`, "instruction is required"},
			{`{"instruction":"` + long + `"}`, "instruction is over 16384 bytes"},
			{`{"instruction":"go\u0000"}`, "instruction must be UTF-8 text without NUL"},
			{`{"text":"go"}`, `invalid arguments: json: unknown field "text"`},
		}
		for _, c := range cases {
			f, cmds := lifecycleFixture(t)
			a := f.rpc("tools/call", `{"name":"`+tool+`","arguments":`+c.args+`}`)
			if a.Error == nil || a.Error.Message != c.want {
				t.Errorf("%s(%.40s): %+v, want %q", tool, c.args, a.Error, c.want)
			}
			if len(cmds.accepted) != 0 {
				t.Errorf("%s(%.40s): commands %+v, want none", tool, c.args, cmds.accepted)
			}
		}
		f, cmds := lifecycleFixture(t)
		accepted(t, f.call(tool, `{"instruction":"`+longest+`"}`))
		if len(cmds.accepted) != 1 || cmds.accepted[0].Text != longest {
			t.Errorf("%s: the longest instruction was not stored whole", tool)
		}
	}
}

// TestRelayToolsKeepTheAsksScope: each tool reaches a task directly
// related to the asked one, and refuses a second hop's, an unrelated or
// a missing task alike.
func TestRelayToolsKeepTheAsksScope(t *testing.T) {
	for _, c := range relayCases {
		t.Run(c.tool, func(t *testing.T) {
			f, cmds := lifecycleFixture(t)
			if a := accepted(t, f.call(c.tool, withTaskID(c.args, "8"))); a.TaskID != 8 {
				t.Errorf("answer %+v, want task 8", a)
			}
			for _, id := range []string{"10", "11", "99"} {
				got := f.callError(c.tool, withTaskID(c.args, id))
				if want := "task " + id + " is neither your task nor directly related to it"; got != want {
					t.Errorf("task %s: %q, want %q", id, got, want)
				}
			}
			if len(cmds.accepted) != 1 || cmds.accepted[0].Task != 2074 || cmds.accepted[0].Name != c.command.Name {
				t.Errorf("commands %+v, want one %s on the parent (Vikunja 2074)", cmds.accepted, c.command.Name)
			}
		})
	}
}

// TestRelayToolsRefuseAnArchivedTask: each tool refuses an archived
// task at once, the asked one or a related one, as the worker refuses
// the web app's do on it.
func TestRelayToolsRefuseAnArchivedTask(t *testing.T) {
	for _, c := range relayCases {
		f, cmds := lifecycleFixture(t)
		f.store.archived = map[int64]bool{7: true, 8: true}
		for _, tc := range []struct{ args, id string }{{c.args, "7"}, {withTaskID(c.args, "8"), "8"}} {
			want := "task " + tc.id + " is archived (read-only): Gordon refuses every command on it but a cancel " +
				"of a run still live and a go or no-go on its agent's subtasks (task-archived)"
			if got := f.callError(c.tool, tc.args); got != want {
				t.Errorf("%s task %s: %q, want %q", c.tool, tc.id, got, want)
			}
		}
		if len(cmds.accepted) != 0 {
			t.Errorf("%s: commands %+v, want none", c.tool, cmds.accepted)
		}
	}
}

// TestRelayToolsNeedAnAskNamingItsAgent: an ask token without its agent
// is refused by both tools; a run's task token does not reach them.
func TestRelayToolsNeedAnAskNamingItsAgent(t *testing.T) {
	f, cmds := withCommands(t)
	k := keyring(t)
	for _, c := range relayCases {
		f.token = k.MintAsk(ownTask)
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

// TestRelayToolDefinitions: each requires the instruction, bounded as the
// web app's message, say it is recorded as the ask's relay, take task_id
// and request_id, are not destructive and end with the archived and
// owner's command notes; send_do is the way to resume a task that has
// run, which start_task's description points to.
func TestRelayToolDefinitions(t *testing.T) {
	for _, name := range []string{ToolSendDo} {
		tl := toolNamed(askToolList, name)
		props := tl.InputSchema["properties"].(map[string]any)
		if got := slices.Sorted(maps.Keys(props)); !reflect.DeepEqual(got, []string{"instruction", "request_id", "task_id"}) {
			t.Errorf("%s: properties %v", name, got)
		}
		if got := tl.InputSchema["required"]; !reflect.DeepEqual(got, []string{"instruction"}) {
			t.Errorf("%s: required %#v", name, got)
		}
		if got := props["instruction"].(map[string]any)["maxLength"]; got != event.MaxAskText {
			t.Errorf("%s: instruction maxLength %v, want %d", name, got, event.MaxAskText)
		}
		if got := tl.Annotations["destructiveHint"]; got != false {
			t.Errorf("%s: destructiveHint %v", name, got)
		}
		if !strings.Contains(tl.Description, "Gordon records it as yours, relaying the owner") ||
			!strings.HasSuffix(tl.Description, relayNote+archivedNote+ownerCommandNote) {
			t.Errorf("%s: description %q", name, tl.Description)
		}
	}
	if d := toolNamed(askToolList, ToolSendDo).Description; !strings.Contains(d, "start_task is refused (in-progress)") {
		t.Errorf("send_do: description %q", d)
	}
	if d := toolNamed(askToolList, ToolSendDo).Description; !strings.Contains(d, "on a task not started, its start") ||
		!strings.Contains(d, "on a done or won't-do task, refused") || strings.Contains(d, "plan") {
		t.Errorf("send_do: description %q, want the start and the closed refusal, no plan", d)
	}
	if d := toolNamed(askToolList, ToolStartTask).Description; !strings.Contains(d, "send_do resumes it") {
		t.Errorf("start_task: description %q", d)
	}
}

// TestSendPlanIsGone: the plan mode's relay tool is no ask tool and no
// tool at all: an ask's call of it is an unknown tool, nothing queued,
// and the ask's instructions no longer name it.
func TestSendPlanIsGone(t *testing.T) {
	const sendPlan = "send_plan"
	if slices.ContainsFunc(askToolList, func(tl tool) bool { return tl.Name == sendPlan }) || slices.Contains(Tools, sendPlan) {
		t.Fatalf("%s is still a tool", sendPlan)
	}
	f, cmds := lifecycleFixture(t)
	a := f.rpc("tools/call", `{"name":"`+sendPlan+`","arguments":{"instruction":"Plan the split."}}`)
	if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != "unknown tool: "+sendPlan {
		t.Errorf("%s: %+v, want unknown tool", sendPlan, a.Error)
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
	if got := f.rpc("initialize", `{}`); got.Error != nil || strings.Contains(string(got.Result), sendPlan) {
		t.Errorf("initialize: %+v names %s", got, sendPlan)
	}
}
