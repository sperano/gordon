package mcp

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// messageCases are the thread tools, a call of each and the command it
// sends (its key and task aside).
var messageCases = []struct {
	tool, args string
	command    event.Command
}{
	{ToolAddNote, `{"text":"tried *X*: no luck"}`, event.Command{Name: event.CommandNote, Text: "tried *X*: no luck"}},
	{ToolRetract, `{}`, event.Command{Name: event.CommandRetract}},
	{ToolRetract, `{"message":42}`, event.Command{Name: event.CommandRetract, Message: 42}},
	{ToolRetract, `{"comment":3301}`, event.Command{Name: event.CommandRetract, Comment: 3301}},
}

// TestMessageToolsSendTheOwnersCommand: each tool stores its owner's
// command on the asked task, keyed by the tool, recorded as the ask's
// agent's.
func TestMessageToolsSendTheOwnersCommand(t *testing.T) {
	for _, c := range messageCases {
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

// TestMessageToolsRefuseBadArguments: a missing, blank or oversized note,
// a retract naming both a message and a comment or a zero or negative id
// (0 would otherwise retract every queued message), and
// another tool's argument are refused before anything is stored.
func TestMessageToolsRefuseBadArguments(t *testing.T) {
	long := strings.Repeat("n", event.MaxAskText+1)
	cases := []struct{ tool, args, want string }{
		{ToolAddNote, `{}`, "text is required"},
		{ToolAddNote, `{"text":"  "}`, "text is required"},
		{ToolAddNote, `{"text":"` + long + `"}`, "text is over 16384 bytes"},
		{ToolAddNote, `{"text":"n","message":1}`, `invalid arguments: json: unknown field "message"`},
		{ToolRetract, `{"message":1,"comment":2}`, "retract takes a comment or a message, not both"},
		{ToolRetract, `{"message":-1}`, "message must be a positive Gordon message id"},
		{ToolRetract, `{"comment":-1}`, "comment must be a positive comment id"},
		{ToolRetract, `{"message":0}`, "message must be a positive Gordon message id"},
		{ToolRetract, `{"comment":0}`, "comment must be a positive comment id"},
		{ToolRetract, `{"text":"n"}`, `invalid arguments: json: unknown field "text"`},
	}
	for _, c := range cases {
		f, cmds := lifecycleFixture(t)
		a := f.rpc("tools/call", `{"name":"`+c.tool+`","arguments":`+c.args+`}`)
		if a.Error == nil || a.Error.Message != c.want {
			t.Errorf("%s(%.40s): %+v, want %q", c.tool, c.args, a.Error, c.want)
		}
		if len(cmds.accepted) != 0 {
			t.Errorf("%s(%.40s): commands %+v, want none", c.tool, c.args, cmds.accepted)
		}
	}
}

// TestMessageToolsKeepTheAsksScope: each tool reaches a task directly
// related to the asked one, and refuses a second hop's, an unrelated or
// a missing task alike.
func TestMessageToolsKeepTheAsksScope(t *testing.T) {
	for _, c := range messageCases {
		t.Run(c.tool+c.args, func(t *testing.T) {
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

// TestMessageToolsRefuseAnArchivedTask: each tool refuses an archived
// task at once, the asked one or a related one.
func TestMessageToolsRefuseAnArchivedTask(t *testing.T) {
	for _, c := range messageCases {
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

// TestMessageToolsNeedAnAskNamingItsAgent: an ask token without its
// agent is refused by every tool; a run's task token does not reach them.
func TestMessageToolsNeedAnAskNamingItsAgent(t *testing.T) {
	f, cmds := withCommands(t)
	k := keyring(t)
	for _, c := range messageCases {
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

// TestMessageToolDefinitions: add_note requires its text and says it is
// no reply and starts nothing; retract takes an optional message or
// comment and is destructive; both take task_id and request_id and end
// with the archived and owner's command notes.
func TestMessageToolDefinitions(t *testing.T) {
	cases := []struct {
		tool        string
		props       []string
		required    any
		destructive bool
		says        string
	}{
		{ToolAddNote, []string{"request_id", "task_id", "text"}, []string{"text"}, false,
			"starts nothing: no run, no ask, and no model reads it (read_transcript leaves notes out). It is not " +
				"your answer: your reply is the ask's, which Gordon records from your turn's text."},
		{ToolRetract, []string{"comment", "message", "request_id", "task_id"}, nil, true,
			"with nothing queued, Gordon refuses it (nothing-queued)."},
	}
	for _, c := range cases {
		tl := toolNamed(askToolList, c.tool)
		props := slices.Sorted(maps.Keys(tl.InputSchema["properties"].(map[string]any)))
		if !reflect.DeepEqual(props, c.props) {
			t.Errorf("%s: properties %v, want %v", c.tool, props, c.props)
		}
		if got := tl.InputSchema["required"]; !reflect.DeepEqual(got, c.required) {
			t.Errorf("%s: required %#v, want %#v", c.tool, got, c.required)
		}
		if got := tl.Annotations["destructiveHint"]; got != c.destructive {
			t.Errorf("%s: destructiveHint %v, want %v", c.tool, got, c.destructive)
		}
		if !strings.Contains(tl.Description, c.says) || !strings.HasSuffix(tl.Description, archivedNote+ownerCommandNote) {
			t.Errorf("%s: description %q", c.tool, tl.Description)
		}
	}
}

// TestRetractCommentProperty: retract's comment argument is described
// without naming the tracker the comment came from.
func TestRetractCommentProperty(t *testing.T) {
	props := toolNamed(askToolList, ToolRetract).InputSchema["properties"].(map[string]any)
	want := "Comment id of a queued /gordon comment, in place of message."
	if got := props["comment"].(map[string]any)["description"]; got != want {
		t.Errorf("comment description %q, want %q", got, want)
	}
}
