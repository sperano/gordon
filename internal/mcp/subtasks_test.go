package mcp

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// fakeSubtasks answers the own task's agent subtasks and latest run.
type fakeSubtasks struct {
	have route.AgentSubtasks
	// of are the subtasks of tasks other than ownTask, by Vikunja id.
	of  map[int64]route.AgentSubtasks
	run string
	// err fails AgentSubtasksOf.
	err error
}

func (f *fakeSubtasks) AgentSubtasksOf(_ context.Context, task int64) (route.AgentSubtasks, error) {
	if f.err != nil {
		return route.AgentSubtasks{}, f.err
	}
	if task != ownTask {
		return f.of[task], nil
	}
	return f.have, nil
}

func (f *fakeSubtasks) LatestTaskRun(context.Context, int64) (string, error) { return f.run, nil }

// withSubtasks is withCommands with a subtask reader.
func withSubtasks(t *testing.T) (*fixture, *fakeCommands, *fakeSubtasks) {
	f, cmds := withCommands(t)
	subs := &fakeSubtasks{run: "vik-2080-gordon-impl-opus"}
	f.server = New(keyring(t), Reads{Store: f.store, Commands: cmds, Subtasks: subs}, "abc123",
		func(tool, result string) { f.observed = append(f.observed, tool+"/"+result) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	return f, cmds, subs
}

const batchArgs = `{"subtasks":[{"title":"Ask","mode":"discuss"},
	{"title":"Do","mode":"do","agent":"codex","effort":"high","blocked_by":[0]}],"wake_when_done":true}`

// TestCreateSubtasksQueuesTheBatch: create_subtasks queues one
// create-subtasks command on the own task, its subtasks and wake.
func TestCreateSubtasksQueuesTheBatch(t *testing.T) {
	f, cmds, _ := withSubtasks(t)
	a := accepted(t, f.call(ToolCreateSubtasks, batchArgs))
	want := event.Command{Task: ownTask, Name: event.CommandCreateSubtasks, Subtasks: &event.CommandSubtasks{
		Items: []event.CommandNewSubtask{{Title: "Ask", Mode: event.SubtaskDiscuss},
			{Title: "Do", Mode: event.SubtaskDo, Agent: "codex", Effort: "high", BlockedBy: []int{0}}},
		Wake: true}}
	if len(cmds.accepted) != 1 {
		t.Fatalf("commands %+v", cmds.accepted)
	}
	got := cmds.accepted[0]
	want.Key = got.Key
	if !reflect.DeepEqual(got, want) || got.Key != event.AgentKeyPrefix+ToolCreateSubtasks+"-"+a.RequestID ||
		!strings.HasPrefix(a.RequestID, derivedKeyPrefix) || a.Note != subtasksNote {
		t.Fatalf("command %+v, answer %+v; want %+v under a derived id", got, a, want)
	}
}

// TestCreateSubtasksReadsPlanAsDiscuss: a plan subtask is queued as the
// command's discuss one, the same request as the call naming discuss.
func TestCreateSubtasksReadsPlanAsDiscuss(t *testing.T) {
	f, cmds, _ := withSubtasks(t)
	discuss := accepted(t, f.call(ToolCreateSubtasks, batchArgs))
	plan := accepted(t, f.call(ToolCreateSubtasks, strings.Replace(batchArgs, `"discuss"`, `"plan"`, 1)))
	if len(cmds.accepted) != 1 || cmds.accepted[0].Subtasks.Items[0].Mode != event.SubtaskDiscuss {
		t.Fatalf("commands %+v, want one with a discuss subtask", cmds.accepted)
	}
	if !plan.Duplicate || plan.RequestID != discuss.RequestID {
		t.Fatalf("plan call %+v, want the discuss call's duplicate %q", plan, discuss.RequestID)
	}
}

// TestDerivedRequestIDIsPerRun: without request_id, the same call in the
// same run is a duplicate (a retry), in a later run a new request; a
// request_id given is kept.
func TestDerivedRequestIDIsPerRun(t *testing.T) {
	f, cmds, subs := withSubtasks(t)
	first := accepted(t, f.call(ToolCreateSubtasks, batchArgs))
	if again := accepted(t, f.call(ToolCreateSubtasks, batchArgs)); !again.Duplicate || again.RequestID != first.RequestID {
		t.Fatalf("retry %+v, want the first's duplicate", again)
	}
	subs.run = "vik-2080-gordon-wake-w1"
	if later := accepted(t, f.call(ToolCreateSubtasks, batchArgs)); later.Duplicate || later.RequestID == first.RequestID {
		t.Fatalf("later run %+v, want a new request", later)
	}
	if other := accepted(t, f.call(ToolCreateSubtasks, `{"subtasks":[{"title":"Other","mode":"do"}]}`)); other.Duplicate {
		t.Fatalf("another batch %+v, want a new request", other)
	}
	given := accepted(t, f.call(ToolWaitSubtasks, `{"request_id":"mine"}`))
	if given.RequestID != "mine" || len(cmds.accepted) != 4 {
		t.Fatalf("given %+v, %d commands", given, len(cmds.accepted))
	}
}

// TestDerivedRequestIDSurvivesALimitRestart: a limit restart resumes the
// same logical run as <name>-retry<n>: its repeat of the run's call is
// the first's duplicate, while a later run of the task (a wake) is a new
// request.
func TestDerivedRequestIDSurvivesALimitRestart(t *testing.T) {
	f, _, subs := withSubtasks(t)
	first := accepted(t, f.call(ToolCreateSubtasks, batchArgs))
	for _, retry := range []string{"vik-2080-gordon-impl-opus-retry1", "vik-2080-gordon-impl-opus-retry2"} {
		subs.run = retry
		if again := accepted(t, f.call(ToolCreateSubtasks, batchArgs)); !again.Duplicate ||
			again.RequestID != first.RequestID {
			t.Fatalf("%s: %+v, want the first's duplicate", retry, again)
		}
	}
	subs.run = "vik-2080-gordon-wake-w1-retry1"
	if later := accepted(t, f.call(ToolCreateSubtasks, batchArgs)); later.Duplicate {
		t.Fatalf("a restarted wake run %+v, want a new request", later)
	}
}

// TestCreateSubtasksBounds: a nested task, a batch past the per-task cap
// or the per-call cap, and a forward blocker are refused, nothing queued.
func TestCreateSubtasksBounds(t *testing.T) {
	many := `{"subtasks":[` + strings.Repeat(`{"title":"T","mode":"do"},`, event.MaxSubtasksPerCommand) +
		`{"title":"T","mode":"do"}]}`
	cases := []struct {
		name, args string
		have       route.AgentSubtasks
		want       string
	}{
		{"nested", batchArgs, route.AgentSubtasks{Nested: true}, "creates no subtasks"},
		{"per task", batchArgs, route.AgentSubtasks{Items: make([]route.AgentSubtask, route.MaxAgentSubtasksPerTask-1)},
			"agent subtasks of at most"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, cmds, subs := withSubtasks(t)
			subs.have = c.have
			if msg := f.callError(ToolCreateSubtasks, c.args); !strings.Contains(msg, c.want) || len(cmds.accepted) != 0 {
				t.Errorf("error %q, commands %+v; want %q, none", msg, cmds.accepted, c.want)
			}
		})
	}
	// Arguments the command refuses are invalid params, nothing queued.
	for name, args := range map[string]string{"per call": many,
		"forward blocker": `{"subtasks":[{"title":"A","mode":"do","blocked_by":[1]},{"title":"B","mode":"do"}]}`,
		"ask mode":        `{"subtasks":[{"title":"A","mode":"ask"}]}`} {
		f, cmds, _ := withSubtasks(t)
		a := f.rpc("tools/call", `{"name":"create_subtasks","arguments":`+args+`}`)
		if a.Error == nil || strings.Contains(a.Error.Message, "malformed") || len(cmds.accepted) != 0 {
			t.Errorf("%s: %+v, want invalid params, none queued", name, a.Error)
		}
	}
}

// TestCreateSubtaskIsOneProposal: create_subtask queues create_subtasks'
// command with one do subtask.
func TestCreateSubtaskIsOneProposal(t *testing.T) {
	f, cmds := withCommands(t)
	a := accepted(t, f.call(ToolCreateSubtask, `{"title":"Split","description":"Do *it*"}`))
	want := event.Command{Key: "mcp-create_subtask-r1", Task: ownTask, Name: event.CommandCreateSubtasks,
		Subtasks: &event.CommandSubtasks{Items: []event.CommandNewSubtask{
			{Title: "Split", Description: "Do *it*", Mode: event.SubtaskDo}}}}
	if !reflect.DeepEqual(cmds.accepted, []event.Command{want}) || a.Note != subtasksNote {
		t.Fatalf("commands %+v, answer %+v", cmds.accepted, a)
	}
}

// TestWaitForSubtasksTakesGordonIDs: wait_for_subtasks queues the wake
// request over the subtasks' Vikunja ids; an unknown id is refused.
func TestWaitForSubtasksTakesGordonIDs(t *testing.T) {
	f, cmds, _ := withSubtasks(t)
	a := accepted(t, f.call(ToolWaitSubtasks, `{"task_ids":[9]}`))
	if len(cmds.accepted) != 1 || !reflect.DeepEqual(cmds.accepted[0].WaitFor, []int64{2108}) ||
		cmds.accepted[0].Name != event.CommandWaitSubtasks || a.Note != waitNote {
		t.Fatalf("commands %+v, answer %+v", cmds.accepted, a)
	}
	if msg := f.callError(ToolWaitSubtasks, `{"task_ids":[99]}`); !strings.Contains(msg, "not a subtask you created") {
		t.Errorf("unknown id: %q", msg)
	}
}

// TestNoToolDecidesProposals: no tool sends the owner's go or no-go:
// the agent cannot approve its own proposals through the MCP server (the
// store refuses such an agent row too).
func TestNoToolDecidesProposals(t *testing.T) {
	for _, name := range Tools {
		if strings.Contains(name, "approve") || strings.Contains(name, "reject") {
			t.Errorf("tool %s", name)
		}
	}
	for _, c := range event.OwnerSubtaskCommands {
		f, cmds := withCommands(t)
		tool := strings.ReplaceAll(string(c), "-", "_")
		a := f.rpc("tools/call", `{"name":"`+tool+`","arguments":{}}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != "unknown tool: "+tool || len(cmds.accepted) != 0 {
			t.Errorf("%s: answer %+v, commands %+v; want unknown tool, none accepted", c, a, cmds.accepted)
		}
	}
}
