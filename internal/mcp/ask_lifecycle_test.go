package mcp

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// lifecycleCases are the lifecycle tools and the command each sends.
var lifecycleCases = []struct {
	tool    string
	command event.CommandName
}{
	{ToolStartTask, event.CommandStart},
	{ToolCancelTask, event.CommandCancel},
	{ToolRestartTask, event.CommandRestart},
	{ToolCloseTask, event.CommandClose},
	{ToolCompleteTask, event.CommandComplete},
	{ToolDeleteTask, event.CommandDelete},
}

// lifecycleFixture is the fixture with an inbox and an ask token naming
// its agent.
func lifecycleFixture(t *testing.T) (*fixture, *fakeCommands) {
	t.Helper()
	f, cmds := withCommands(t)
	f.token = askAsToken(t)
	return f, cmds
}

// TestLifecycleToolsSendTheOwnersCommand: each tool stores its owner's
// command on the asked task, keyed by the tool, recorded as the ask's
// agent's.
func TestLifecycleToolsSendTheOwnersCommand(t *testing.T) {
	for _, c := range lifecycleCases {
		t.Run(c.tool, func(t *testing.T) {
			f, cmds := lifecycleFixture(t)
			a := accepted(t, f.call(c.tool, `{}`))
			want := event.Command{Key: "mcp-ask-" + c.tool + "-r1", Task: ownTask, Name: c.command}
			if !reflect.DeepEqual(cmds.accepted, []event.Command{want}) || !reflect.DeepEqual(cmds.askers, []string{askAgent}) {
				t.Errorf("commands %+v by %v, want %+v by %s", cmds.accepted, cmds.askers, want, askAgent)
			}
			if a != (Accepted{TaskID: 7, RequestID: "r1", Note: acceptedNote}) {
				t.Errorf("answer %+v", a)
			}
		})
	}
}

// TestStartTaskTakesAnAgent: start_task's agent goes into the start; an
// agent that is no agent name is refused as startTask refuses it.
func TestStartTaskTakesAnAgent(t *testing.T) {
	f, cmds := lifecycleFixture(t)
	accepted(t, f.call(ToolStartTask, `{"agent":"codex","request_id":"go"}`))
	want := event.Command{Key: "mcp-ask-start_task-go", Task: ownTask, Name: event.CommandStart, Agent: "codex"}
	if !reflect.DeepEqual(cmds.accepted, []event.Command{want}) {
		t.Errorf("commands %+v, want %+v", cmds.accepted, want)
	}
	a := f.rpc("tools/call", `{"name":"start_task","arguments":{"agent":"claude opus"}}`)
	if a.Error == nil || a.Error.Message != "agent must be 1 to 64 characters of A-Z a-z 0-9 . _ -" {
		t.Errorf("bad agent: %+v, want refused", a)
	}
	if len(cmds.accepted) != 1 {
		t.Errorf("commands %+v, want only the first start", cmds.accepted)
	}
}

// TestLifecycleToolsButStartTakeNoAgent: the other tools refuse an agent
// argument rather than drop it.
func TestLifecycleToolsButStartTakeNoAgent(t *testing.T) {
	f, cmds := lifecycleFixture(t)
	for _, c := range lifecycleCases[1:] {
		a := f.rpc("tools/call", `{"name":"`+c.tool+`","arguments":{"agent":"codex"}}`)
		if a.Error == nil || a.Error.Message != `invalid arguments: json: unknown field "agent"` {
			t.Errorf("%s: %+v, want unknown field agent", c.tool, a)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
}

// TestLifecycleToolsReachAnyTask: each tool reaches any task, related to the asked one or
// not, and refuses a missing one as not found.
func TestLifecycleToolsReachAnyTask(t *testing.T) {
	for _, c := range lifecycleCases {
		t.Run(c.tool, func(t *testing.T) {
			f, cmds := lifecycleFixture(t)
			checkReachesAnyTask(t, f, cmds, c.tool, func(id string) string { return `{"task_id":` + id + `}` }, c.command)
		})
	}
}

// TestLifecycleToolsRefuseAnArchivedTask: every tool but cancel_task
// refuses an archived task at once, the asked one or a related one; a
// cancel is left to the worker, which still stops a live run.
func TestLifecycleToolsRefuseAnArchivedTask(t *testing.T) {
	for _, c := range lifecycleCases {
		t.Run(c.tool, func(t *testing.T) {
			f, cmds := lifecycleFixture(t)
			f.store.archived = map[int64]bool{7: true, 8: true}
			if c.command == event.CommandCancel {
				accepted(t, f.call(c.tool, `{}`))
				accepted(t, f.call(c.tool, `{"task_id":8}`))
				if len(cmds.accepted) != 2 {
					t.Errorf("commands %+v, want both cancels", cmds.accepted)
				}
				return
			}
			for _, tc := range []struct{ args, id string }{{`{}`, "7"}, {`{"task_id":8}`, "8"}} {
				want := "task " + tc.id + " is archived (read-only): Gordon refuses every command on it but a cancel " +
					"of a run still live and a go or no-go on its agent's subtasks that starts nothing (task-archived)"
				if got := f.callError(c.tool, tc.args); got != want {
					t.Errorf("task %s: %q, want %q", tc.id, got, want)
				}
			}
			if a := accepted(t, f.call(c.tool, `{"task_id":9}`)); a.TaskID != 9 {
				t.Errorf("open subtask: answer %+v, want task 9", a)
			}
			if len(cmds.accepted) != 1 || cmds.accepted[0].Task != 9 {
				t.Errorf("commands %+v, want only the open subtask's", cmds.accepted)
			}
		})
	}
}

// TestLifecycleToolsArchiveReadFails: a failed archive read sends
// nothing and answers unavailable.
func TestLifecycleToolsArchiveReadFails(t *testing.T) {
	f, cmds := lifecycleFixture(t)
	f.store.archErr = errors.New("pool closed")
	if got, want := f.callError(ToolCloseTask, `{}`), "task row unavailable, retry later"; got != want {
		t.Errorf("close: %q, want %q", got, want)
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
}

// TestLifecycleToolsRefuseABadRequestID: a request_id outside its
// characters is refused before anything is read or stored.
func TestLifecycleToolsRefuseABadRequestID(t *testing.T) {
	f, cmds := lifecycleFixture(t)
	a := f.rpc("tools/call", `{"name":"close_task","arguments":{"request_id":"a b"}}`)
	if a.Error == nil || a.Error.Message != "request_id must be 1 to 64 characters of A-Z a-z 0-9 . _ : ~ -" {
		t.Errorf("bad request_id: %+v, want refused", a)
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
}

// TestLifecycleToolsNeedAnAskNamingItsAgent: an ask token without its
// agent is refused by every tool; a run's task token does not reach them,
// but its own start_task (run_start_test.go).
func TestLifecycleToolsNeedAnAskNamingItsAgent(t *testing.T) {
	f, cmds := withCommands(t)
	k := keyring(t)
	for _, c := range lifecycleCases {
		f.token = askToken(t, ownTask)
		if got := f.callError(c.tool, `{}`); got != errNotAsk {
			t.Errorf("%s, ask without agent: %q, want %q", c.tool, got, errNotAsk)
		}
		if c.tool == ToolStartTask {
			continue // a task token's own start_task: run_start_test.go
		}
		f.token = k.Mint(ownTask)
		if a := f.rpc("tools/call", `{"name":"`+c.tool+`","arguments":{}}`); a.Error == nil ||
			a.Error.Message != "unknown tool: "+c.tool {
			t.Errorf("%s, task token: %+v, want unknown tool", c.tool, a)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
}

// TestLifecycleToolsWithoutInbox: without an inbox the tools answer
// unavailable.
func TestLifecycleToolsWithoutInbox(t *testing.T) {
	f := newFixture(t)
	f.token = askAsToken(t)
	if got, want := f.callError(ToolDeleteTask, `{}`), "write tools unavailable here"; got != want {
		t.Errorf("delete: %q, want %q", got, want)
	}
}

// TestLifecycleToolDefinitions: only start_task takes an agent; every tool
// takes task_id; the tools that stop, delete or close something are destructive;
// start_task says how an unapproved proposal is refused and every tool
// but cancel_task that an archived task is.
func TestLifecycleToolDefinitions(t *testing.T) {
	for _, c := range lifecycleCases {
		tl := toolNamed(askToolList, c.tool)
		props := tl.InputSchema["properties"].(map[string]any)
		if _, ok := props["agent"]; ok != (c.tool == ToolStartTask) || props["task_id"] == nil {
			t.Errorf("%s: properties %v", c.tool, props)
		}
		if got, want := tl.Annotations["destructiveHint"], c.tool != ToolStartTask; got != want {
			t.Errorf("%s: destructiveHint %v, want %v", c.tool, got, want)
		}
		if got, want := strings.Contains(tl.Description, archivedNote), c.tool != ToolCancelTask; got != want {
			t.Errorf("%s: archived note %v, want %v: %q", c.tool, got, want, tl.Description)
		}
		if !strings.HasSuffix(tl.Description, ownerCommandNote) {
			t.Errorf("%s: description %q lacks the owner's command note", c.tool, tl.Description)
		}
	}
	if d := toolNamed(askToolList, ToolStartTask).Description; !strings.Contains(d, "(proposed or rejected: "+
		"proposal-not-approved): only the owner's go approves a proposal (the web app, or approve_subtasks when "+
		"the owner's message asks for it)") {
		t.Errorf("start_task: description %q does not say how a proposal is refused", d)
	}
}

// TestStartTaskPointsAtRestartTask: start_task, refused on a task that
// has run, sends a task whose run failed to restart_task, whose
// description names its refusals.
func TestStartTaskPointsAtRestartTask(t *testing.T) {
	start := toolNamed(askToolList, ToolStartTask).Description
	if !strings.Contains(start, "restart_task restarts its latest run when that run failed, send_do resumes it otherwise") {
		t.Errorf("start_task description %q", start)
	}
	restart := toolNamed(askToolList, ToolRestartTask).Description
	for _, reason := range []string{"never-ran", "(running)", "not-failed", "failed-run-pruned", "task-done"} {
		if !strings.Contains(restart, reason) {
			t.Errorf("restart_task description lacks %s: %q", reason, restart)
		}
	}
}
