package mcp

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// withAskCreate is withAskCommands with the asked task's proposals have.
func withAskCreate(t *testing.T, have route.AgentSubtasks) (*fixture, *fakeCommands) {
	f, cmds := withAskCommands(t)
	f.server.reads.Subtasks.(*fakeSubtasks).have = have
	return f, cmds
}

// TestAskCreateTaskQueuesAStandaloneProposal: an ask's create_task
// queues a standalone create-subtasks on the asked task, one item in the
// project named (the asked task's when omitted), an omitted mode read as
// do, under the tool's key; its answer says the task waits for the
// owner's go on the asked task.
func TestAskCreateTaskQueuesAStandaloneProposal(t *testing.T) {
	f, cmds := withAskCreate(t, route.AgentSubtasks{})
	first := accepted(t, f.call(ToolCreateTask, `{"project":"dummy","title":"Flaky test","description":"Seen in CI.",`+
		`"agent":"codex","effort":"high"}`))
	second := accepted(t, f.call(ToolCreateTask, `{"title":"Docs","mode":"do","request_id":"mine"}`))
	if first != (Accepted{TaskID: ownTask, RequestID: "r1", Note: askCreateTaskNote}) ||
		second != (Accepted{TaskID: ownTask, RequestID: "mine", Note: askCreateTaskNote}) {
		t.Fatalf("answers %+v %+v", first, second)
	}
	want := []event.Command{
		{Key: "mcp-create_task-r1", Task: ownTask, Name: event.CommandCreateSubtasks,
			Subtasks: &event.CommandSubtasks{Standalone: true, Items: []event.CommandNewSubtask{{Title: "Flaky test",
				Description: "Seen in CI.", Mode: event.SubtaskDo, Agent: "codex", Effort: "high", Project: "dummy"}}}},
		{Key: "mcp-create_task-mine", Task: ownTask, Name: event.CommandCreateSubtasks,
			Subtasks: &event.CommandSubtasks{Standalone: true, Items: []event.CommandNewSubtask{{Title: "Docs",
				Mode: event.SubtaskDo, Project: "gordon"}}}},
	}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Fatalf("commands %+v, want %+v", cmds.accepted, want)
	}
	if len(cmds.filers) != 0 {
		t.Errorf("filers %v: an ask's create_task files no backlog task", cmds.filers)
	}
}

// TestAskCreateTaskOnANestedTask: the asked task being itself an agent's
// subtask does not refuse it: it creates no subtask.
func TestAskCreateTaskOnANestedTask(t *testing.T) {
	f, cmds := withAskCreate(t, route.AgentSubtasks{Nested: true, Own: route.ProposalApproved})
	accepted(t, f.call(ToolCreateTask, `{"title":"T"}`))
	if len(cmds.accepted) != 1 {
		t.Fatalf("commands %+v", cmds.accepted)
	}
}

// TestAskCreateTaskOnManyProposals: a task holding many proposals
// already, subtasks and standalone tasks, still files another.
func TestAskCreateTaskOnManyProposals(t *testing.T) {
	f, cmds := withAskCreate(t, route.AgentSubtasks{Items: make([]route.AgentSubtask, manyProposals),
		Tasks: make([]route.AgentSubtask, manyProposals)})
	accepted(t, f.call(ToolCreateTask, `{"title":"T"}`))
	if len(cmds.accepted) != 1 {
		t.Fatalf("commands %+v, want the one create", cmds.accepted)
	}
}

// TestAskCreateTaskRefusals: an unconfigured project and a mode no
// agent's task takes are refused, nothing queued.
func TestAskCreateTaskRefusals(t *testing.T) {
	for _, c := range []struct {
		name, args string
		have       route.AgentSubtasks
		want       string
	}{
		{"unconfigured", `{"project":"nowhere","title":"T"}`, route.AgentSubtasks{},
			`project "nowhere" is not configured in Gordon`},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, cmds := withAskCreate(t, c.have)
			if msg := f.callError(ToolCreateTask, c.args); msg != c.want || len(cmds.accepted) != 0 {
				t.Errorf("error %q, commands %+v; want %q, none", msg, cmds.accepted, c.want)
			}
		})
	}
	f, cmds := withAskCreate(t, route.AgentSubtasks{})
	a := f.rpc("tools/call", `{"name":"create_task","arguments":{"title":"T","mode":"ask"}}`)
	if a.Error == nil || a.Error.Code != codeInvalidParams || !strings.Contains(a.Error.Message, "mode must be one of [do]") ||
		len(cmds.accepted) != 0 {
		t.Fatalf("ask mode: error %+v, commands %+v", a.Error, cmds.accepted)
	}
}

// TestAskCreateTaskListsAProposal: an ask token's create_task says it
// files a proposal the owner decides on the asked task, keeps the task
// token's arguments, and promises no deduplication of a call without
// request_id; a task token's keeps its backlog description.
func TestAskCreateTaskListsAProposal(t *testing.T) {
	a := newAskFixture(t).rpc("tools/list", "")
	var got struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal(a.Result, &got); err != nil {
		t.Fatal(err)
	}
	tl := toolNamed(got.Tools, ToolCreateTask)
	for _, part := range []string{"as a proposal of the asked task", "approve_subtasks, reject_subtasks",
		"waits in its project's backlog until the owner starts it", randomRequestIDNote} {
		if !strings.Contains(tl.Description, part) {
			t.Errorf("description %q lacks %q", tl.Description, part)
		}
	}
	gotSchema, _ := json.Marshal(tl.InputSchema)
	wantSchema, _ := json.Marshal(createTaskTool.InputSchema)
	if string(gotSchema) != string(wantSchema) {
		t.Errorf("schema %s, want the task token's %s", gotSchema, wantSchema)
	}
	if strings.Contains(createTaskTool.Description, "proposal") {
		t.Errorf("a run's create_task %q files a proposal", createTaskTool.Description)
	}
}

// TestAskGetRequestStatusReadsCreateTask: an ask's create_task is a
// command on the asked task, so get_request_status reads it there.
func TestAskGetRequestStatusReadsCreateTask(t *testing.T) {
	reqs := &fakeRequests{rows: []storedCommand{{"command/task/7/mcp-create_task-r1", decided("", 0, 0, "")}}}
	f := withRequests(t, reqs)
	f.token = keyring(t).MintAsk(ownTask)
	r := f.call(ToolGetRequestStatus, `{"tool":"create_task","request_id":"r1"}`)
	want := `{"task_id":7,"tool":"create_task","request_id":"r1","status":"done"}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("answer %s %+v, want %s", r.StructuredContent, r.Content, want)
	}
}
