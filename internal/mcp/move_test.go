package mcp

import (
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// withMoves is withSubtasks whose agent created subtask 9 (task
// key 9) and a proposal not created yet, with projects gordon and dummy
// configured.
func withMoves(t *testing.T) (*fixture, *fakeCommands) {
	f, cmds, subs := withSubtasks(t)
	subs.have = route.AgentSubtasks{Items: []route.AgentSubtask{
		{ID: 1, Subtask: 9, TaskID: 9, State: route.ProposalApproved},
		{ID: 2, State: route.ProposalProposed},
	}}
	projects := func(name string) bool { return name == "gordon" || name == "dummy" }
	f.server = New(keyring(t), Reads{Store: f.store, Asks: liveAsks(), Commands: cmds, Subtasks: subs,
		Projects: projects}, "abc123",
		func(tool, result string) { f.observed = append(f.observed, tool+"/"+result) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	n := 0
	f.server.newRequestID = func() string { n++; return "r" + string(rune('0'+n)) }
	return f, cmds
}

// TestMoveTaskQueuesAMove: the agent moves its own task (task_id
// omitted or its own) or a subtask it created; each call is a move
// command on that Gordon id under the tool's key.
func TestMoveTaskQueuesAMove(t *testing.T) {
	for _, c := range []struct {
		name, args string
		gordonID   int64
		taskID     int64
	}{
		{"own task", `{"project":"dummy"}`, 7, ownTask},
		{"own task by id", `{"project":"dummy","task_id":7}`, 7, ownTask},
		{"created subtask", `{"project":"dummy","task_id":9,"request_id":"m1"}`, 9, 9},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, cmds := withMoves(t)
			got := accepted(t, f.call(ToolMoveTask, c.args))
			key := "mcp-move_task-r1"
			if strings.Contains(c.args, "m1") {
				key = "mcp-move_task-m1"
			}
			if got.TaskID != c.gordonID || got.Note != moveNote || got.Duplicate {
				t.Errorf("answer %+v, want task %d, the move note", got, c.gordonID)
			}
			want := []event.Command{{Key: key, Task: c.taskID, Name: event.CommandMove, Project: "dummy"}}
			if !reflect.DeepEqual(cmds.accepted, want) {
				t.Errorf("accepted %+v, want %+v", cmds.accepted, want)
			}
		})
	}
}

// TestMoveTaskRefusals: a task the agent neither has nor created (a
// related one included), a proposal whose row is another task's, and a
// project Gordon does not route are refused, nothing queued.
func TestMoveTaskRefusals(t *testing.T) {
	for _, c := range []struct {
		name, args, want string
		edit             func(*fakeSubtasks)
	}{
		{"unrelated task", `{"project":"dummy","task_id":12}`, "task 12 is neither your task nor a subtask you created", nil},
		{"related, not created", `{"project":"dummy","task_id":8}`, "task 8 is neither your task nor a subtask you created", nil},
		{"proposal of another row", `{"project":"dummy","task_id":12}`, "task 12 is neither your task nor a subtask you created",
			func(s *fakeSubtasks) { s.have.Items[0].TaskID = 12 }},
		{"unknown project", `{"project":"nowhere"}`, `project "nowhere" is not configured in Gordon`, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, cmds, subs := withSubtasks(t)
			subs.have = route.AgentSubtasks{Items: []route.AgentSubtask{{ID: 1, Subtask: 9, TaskID: 9}}}
			if c.edit != nil {
				c.edit(subs)
			}
			f.server.reads.Projects = func(name string) bool { return name == "dummy" }
			if got := f.callError(ToolMoveTask, c.args); got != c.want {
				t.Errorf("error %q, want %q", got, c.want)
			}
			if len(cmds.accepted) != 0 {
				t.Errorf("accepted %+v, want none", cmds.accepted)
			}
		})
	}
}

// TestMoveTaskReadFailures: a move of another task whose subtask list or
// row cannot be read is unavailable, nothing queued.
func TestMoveTaskReadFailures(t *testing.T) {
	down := errors.New("db down")
	for _, c := range []struct {
		name, want string
		fail       func(*fixture, *fakeSubtasks)
	}{
		{"subtask list", "agent subtasks unavailable, retry later",
			func(_ *fixture, s *fakeSubtasks) { s.err = down }},
		{"task row", "task row unavailable, retry later",
			func(f *fixture, _ *fakeSubtasks) { f.store.idErr = map[int64]error{9: down} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, cmds, subs := withSubtasks(t)
			subs.have = route.AgentSubtasks{Items: []route.AgentSubtask{{ID: 1, Subtask: 9, TaskID: 9}}}
			c.fail(f, subs)
			if got := f.callError(ToolMoveTask, `{"project":"dummy","task_id":9}`); got != c.want {
				t.Errorf("error %q, want %q", got, c.want)
			}
			if len(cmds.accepted) != 0 {
				t.Errorf("accepted %+v, want none", cmds.accepted)
			}
		})
	}
}

// TestMoveTaskWithoutSubtaskReader: without the subtask reader only the
// own task moves; without the project list the worker checks the
// project.
func TestMoveTaskWithoutSubtaskReader(t *testing.T) {
	f, cmds := withCommands(t)
	if got := f.callError(ToolMoveTask, `{"project":"dummy","task_id":9}`); got != "task 9 is neither your task nor a subtask you created" {
		t.Errorf("error %q", got)
	}
	accepted(t, f.call(ToolMoveTask, `{"project":"nowhere"}`))
	want := []event.Command{{Key: "mcp-move_task-r1", Task: ownTask, Name: event.CommandMove, Project: "nowhere"}}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Errorf("accepted %+v, want %+v", cmds.accepted, want)
	}
}

// TestMoveTaskBadProject: a project that is no project name is invalid
// params.
func TestMoveTaskBadProject(t *testing.T) {
	f, cmds := withMoves(t)
	for _, args := range []string{`{"project":"a/b"}`, `{}`} {
		a := f.rpc("tools/call", `{"name":"move_task","arguments":`+args+`}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || !strings.Contains(a.Error.Message, "project must be 1 to 64") {
			t.Errorf("%s: error %+v, want invalid params", args, a.Error)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("accepted %+v, want none", cmds.accepted)
	}
}

// TestMoveTaskTellsTheAgentToMoveItsMisfiledTask: the task token's
// move_task tells its agent to move a misfiled task itself and end its
// run, which the move waits for, and its answer says when the move
// applies.
func TestMoveTaskTellsTheAgentToMoveItsMisfiledTask(t *testing.T) {
	want := "Move your task, or a subtask you created, to another configured project (a misfiled task). When " +
		"your task was filed in the wrong project, move it yourself instead of asking the owner to, say so on " +
		"the task, and end your run: the move waits for the task's live runs, yours included, to end. Refused " +
		"while its pull request is open."
	if got := toolNamed(toolList, ToolMoveTask).Description; got != want {
		t.Errorf("description\n%q\nwant\n%q", got, want)
	}
	wantNote := "Queued: Gordon moves the task from its fresh state once no run of it is live. It refuses " +
		"the move while the task's pull request is open. get_request_status reads what became of it."
	if moveNote != wantNote {
		t.Errorf("note %q, want %q", moveNote, wantNote)
	}
}

// TestTriageMovesItsOwnFiling: the cluster triage moves a task it filed
// (labelled cluster-triage) under its own key; any other task, a missing
// task_id and an unknown project are refused, nothing queued.
func TestTriageMovesItsOwnFiling(t *testing.T) {
	f, cmds := triageFixture(t)
	got := accepted(t, f.call(ToolMoveTask, `{"project":"gordon","task_id":20}`))
	wantNote := "Queued: Gordon moves the task from its fresh state once no run of it is live. It refuses " +
		"the move while the task's pull request is open."
	if got.TaskID != 20 || got.Note != wantNote {
		t.Errorf("answer %+v, want task 20 and the move note without get_request_status, which triage lacks", got)
	}
	want := []event.Command{{Key: "mcp-move_task-r1", Task: 20, Name: event.CommandMove, Project: "gordon"}}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Fatalf("accepted %+v, want %+v", cmds.accepted, want)
	}
	for args, msg := range map[string]string{
		`{"project":"gordon","task_id":7}`:   "task 7 is no cluster triage task",
		`{"project":"nowhere","task_id":20}`: `project "nowhere" is not configured in Gordon`,
	} {
		if got := f.callError(ToolMoveTask, args); got != msg {
			t.Errorf("%s: error %q, want %q", args, got, msg)
		}
	}
	a := f.rpc("tools/call", `{"name":"move_task","arguments":{"project":"gordon"}}`)
	if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != "task_id is required" {
		t.Errorf("no task_id: error %+v, want invalid params", a.Error)
	}
	if len(cmds.accepted) != 1 {
		t.Errorf("accepted %+v, want only the first", cmds.accepted)
	}
}
