package mcp

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// pullCases are the pull request tools, the command each sends and the
// worker's refusals its description names.
var pullCases = []struct {
	tool    string
	command event.CommandName
	says    string
}{
	{ToolRereview, event.CommandReReview, "Gordon refuses it without a pull request (no-open-pull-request), on " +
		"a closed or merged one (pull-request-closed) and on a draft (draft)."},
	{ToolMergeWhenGreen, event.CommandMergeWhenGreen, "Gordon refuses it while auto merge is not configured " +
		"(auto-merge-not-configured) and on a done task (task-done); on a task whose merge is queued already it " +
		"does nothing (auto-merge-set)."},
	{ToolRunSteps, event.CommandRunSteps, "Gordon refuses it while no recipe is allowlisted " +
		"(post-merge-steps-off), on a done task (task-done), with no step pending (no-pending-steps) and while " +
		"the step waits for its ArgoCD Application to sync (waiting-for-argocd); a step already running is " +
		"left to finish (run-active)."},
}

// TestPullToolsSendTheOwnersCommand: each tool stores its owner's
// command on the asked task, keyed by the tool and the given or a fresh
// request id, recorded as the ask's agent's.
func TestPullToolsSendTheOwnersCommand(t *testing.T) {
	for _, c := range pullCases {
		t.Run(c.tool, func(t *testing.T) {
			f, cmds := lifecycleFixture(t)
			a := accepted(t, f.call(c.tool, `{}`))
			b := accepted(t, f.call(c.tool, `{"request_id":"go"}`))
			want := []event.Command{{Key: "mcp-ask-" + c.tool + "-r1", Task: ownTask, Name: c.command},
				{Key: "mcp-ask-" + c.tool + "-go", Task: ownTask, Name: c.command}}
			if !reflect.DeepEqual(cmds.accepted, want) || !reflect.DeepEqual(cmds.askers, []string{askAgent, askAgent}) {
				t.Errorf("commands %+v by %v, want %+v by %s", cmds.accepted, cmds.askers, want, askAgent)
			}
			if a != (Accepted{TaskID: 7, RequestID: "r1", Note: acceptedNote}) ||
				b != (Accepted{TaskID: 7, RequestID: "go", Note: acceptedNote}) {
				t.Errorf("answers %+v, %+v", a, b)
			}
		})
	}
}

// TestPullToolsRefuseOtherArguments: an argument the tool does not take
// is refused rather than dropped, and nothing is stored.
func TestPullToolsRefuseOtherArguments(t *testing.T) {
	f, cmds := lifecycleFixture(t)
	for _, c := range pullCases {
		for _, field := range []string{"agent", "pull_request"} {
			a := f.rpc("tools/call", `{"name":"`+c.tool+`","arguments":{"`+field+`":"x"}}`)
			if want := `invalid arguments: json: unknown field "` + field + `"`; a.Error == nil || a.Error.Message != want {
				t.Errorf("%s(%s): %+v, want %q", c.tool, field, a.Error, want)
			}
		}
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
}

// TestPullToolsKeepTheAsksScope: each tool reaches a task directly
// related to the asked one, and refuses a second hop's, an unrelated or
// a missing task alike.
func TestPullToolsKeepTheAsksScope(t *testing.T) {
	for _, c := range pullCases {
		t.Run(c.tool, func(t *testing.T) {
			f, cmds := lifecycleFixture(t)
			if a := accepted(t, f.call(c.tool, `{"task_id":8}`)); a.TaskID != 8 {
				t.Errorf("answer %+v, want task 8", a)
			}
			for _, id := range []string{"10", "11", "99"} {
				got := f.callError(c.tool, `{"task_id":`+id+`}`)
				if want := "task " + id + " is neither your task nor directly related to it"; got != want {
					t.Errorf("task %s: %q, want %q", id, got, want)
				}
			}
			if len(cmds.accepted) != 1 || cmds.accepted[0].Task != 2074 || cmds.accepted[0].Name != c.command {
				t.Errorf("commands %+v, want one %s on the parent (Vikunja 2074)", cmds.accepted, c.command)
			}
		})
	}
}

// TestPullToolsRefuseAnArchivedTask: each tool refuses an archived task
// at once, the asked one or a related one, and still reaches an open one.
func TestPullToolsRefuseAnArchivedTask(t *testing.T) {
	for _, c := range pullCases {
		t.Run(c.tool, func(t *testing.T) {
			f, cmds := lifecycleFixture(t)
			f.store.archived = map[int64]bool{7: true, 8: true}
			for _, tc := range []struct{ args, id string }{{`{}`, "7"}, {`{"task_id":8}`, "8"}} {
				want := "task " + tc.id + " is archived (read-only): Gordon refuses every command on it but a cancel " +
					"of a run still live and a go or no-go on its agent's subtasks (task-archived)"
				if got := f.callError(c.tool, tc.args); got != want {
					t.Errorf("task %s: %q, want %q", tc.id, got, want)
				}
			}
			if a := accepted(t, f.call(c.tool, `{"task_id":9}`)); a.TaskID != 9 {
				t.Errorf("open subtask: answer %+v, want task 9", a)
			}
			if len(cmds.accepted) != 1 || cmds.accepted[0].Task != 2108 {
				t.Errorf("commands %+v, want only the open subtask's", cmds.accepted)
			}
		})
	}
}

// TestPullToolsNeedAnAskNamingItsAgent: an ask token without its agent
// is refused by every tool; a run's task token does not reach them.
func TestPullToolsNeedAnAskNamingItsAgent(t *testing.T) {
	f, cmds := withCommands(t)
	k := keyring(t)
	for _, c := range pullCases {
		f.token = k.MintAsk(ownTask)
		if got := f.callError(c.tool, `{}`); got != errNotAsk {
			t.Errorf("%s, ask without agent: %q, want %q", c.tool, got, errNotAsk)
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

// TestPullToolDefinitions: each tool takes only task_id and request_id,
// none required, is not destructive, names the worker's refusals and ends
// with the archived and owner's command notes.
func TestPullToolDefinitions(t *testing.T) {
	for _, c := range pullCases {
		tl := toolNamed(askToolList, c.tool)
		props := slices.Sorted(maps.Keys(tl.InputSchema["properties"].(map[string]any)))
		if want := []string{"request_id", "task_id"}; !reflect.DeepEqual(props, want) {
			t.Errorf("%s: properties %v, want %v", c.tool, props, want)
		}
		if got := tl.InputSchema["required"]; got != nil {
			t.Errorf("%s: required %#v, want none", c.tool, got)
		}
		if got := tl.Annotations["destructiveHint"]; got != false {
			t.Errorf("%s: destructiveHint %v, want false", c.tool, got)
		}
		if !strings.Contains(tl.Description, c.says) || !strings.HasSuffix(tl.Description, archivedNote+ownerCommandNote) {
			t.Errorf("%s: description %q", c.tool, tl.Description)
		}
	}
}
