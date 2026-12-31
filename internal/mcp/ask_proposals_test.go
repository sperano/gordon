package mcp

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// proposalCases are the proposal tools, the command each sends and
// whether it is destructive.
var proposalCases = []struct {
	tool        string
	command     event.CommandName
	destructive bool
	// props are the tool's properties, sorted.
	props []string
}{
	{ToolApproveSubtasks, event.CommandApproveSubtasks, false, []string{"request_id", "start", "subtask_ids", "task_id"}},
	{ToolRejectSubtasks, event.CommandRejectSubtasks, true, []string{"request_id", "subtask_ids", "task_id"}},
}

// ownProposals are the own task's proposals: 1 (task 9) and 2 (not
// created yet) waiting, 3 (task 12) approved.
var ownProposals = route.AgentSubtasks{Items: []route.AgentSubtask{
	{ID: 1, Subtask: 9, TaskID: 9, State: route.ProposalProposed},
	{ID: 2, State: route.ProposalProposed},
	{ID: 3, Subtask: 12, TaskID: 12, State: route.ProposalApproved},
}}

// proposalFixture is an ask token naming its agent, over the own task's
// proposals.
func proposalFixture(t *testing.T) (*fixture, *fakeCommands, *fakeSubtasks) {
	t.Helper()
	f, cmds, subs := withSubtasks(t)
	f.token = askAsToken(t)
	subs.have = ownProposals
	n := 0
	f.server.newRequestID = func() string { n++; return "r" + string(rune('0'+n)) }
	return f, cmds, subs
}

// TestProposalToolsSendTheOwnersCommand: each tool stores the owner's go
// or no-go on the asked task, recorded as the ask's agent's: on every
// proposal still waiting without subtask_ids (omitted or null), else on
// the proposals of
// the subtasks it names, a decided one included (the worker finds it
// decided).
func TestProposalToolsSendTheOwnersCommand(t *testing.T) {
	for _, c := range proposalCases {
		t.Run(c.tool, func(t *testing.T) {
			f, cmds, _ := proposalFixture(t)
			a := accepted(t, f.call(c.tool, `{}`))
			b := accepted(t, f.call(c.tool, `{"subtask_ids":[12,9],"request_id":"go"}`))
			accepted(t, f.call(c.tool, `{"subtask_ids":null,"request_id":"null"}`))
			want := []event.Command{
				{Key: "mcp-ask-" + c.tool + "-r1", Task: ownTask, Name: c.command, Proposals: []int64{1, 2}},
				{Key: "mcp-ask-" + c.tool + "-go", Task: ownTask, Name: c.command, Proposals: []int64{3, 1}},
				{Key: "mcp-ask-" + c.tool + "-null", Task: ownTask, Name: c.command, Proposals: []int64{1, 2}}}
			askers := []string{askAgent, askAgent, askAgent}
			if !reflect.DeepEqual(cmds.accepted, want) || !reflect.DeepEqual(cmds.askers, askers) {
				t.Errorf("commands %+v by %v, want %+v by %s", cmds.accepted, cmds.askers, want, askAgent)
			}
			if a != (Accepted{TaskID: 7, RequestID: "r1", Note: acceptedNote}) ||
				b != (Accepted{TaskID: 7, RequestID: "go", Note: acceptedNote}) {
				t.Errorf("answers %+v, %+v", a, b)
			}
		})
	}
}

// TestApproveSubtasksStart: approve_subtasks with start true sends a go
// that also starts the parent's chain, false or omitted a go alone;
// reject_subtasks takes no start, and stores nothing given one.
func TestApproveSubtasksStart(t *testing.T) {
	f, cmds, _ := proposalFixture(t)
	accepted(t, f.call(ToolApproveSubtasks, `{"subtask_ids":[9],"start":true,"request_id":"go"}`))
	accepted(t, f.call(ToolApproveSubtasks, `{"subtask_ids":[9],"start":false,"request_id":"no-start"}`))
	want := []event.Command{
		{Key: "mcp-ask-" + ToolApproveSubtasks + "-go", Task: ownTask, Name: event.CommandApproveSubtasks,
			Proposals: []int64{1}, Start: true},
		{Key: "mcp-ask-" + ToolApproveSubtasks + "-no-start", Task: ownTask, Name: event.CommandApproveSubtasks,
			Proposals: []int64{1}}}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Errorf("commands %+v, want %+v", cmds.accepted, want)
	}
	cmds.accepted = nil
	if got, want := errorOf(f, ToolRejectSubtasks, `{"start":true}`), `invalid arguments: json: unknown field "start"`; got != want {
		t.Errorf("reject with start: %q, want %q", got, want)
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("reject with start: commands %+v, want none", cmds.accepted)
	}
	if d := toolNamed(askToolList, ToolApproveSubtasks).Description; !strings.Contains(d, "With start true, the same "+
		"command also starts the parent's chain") {
		t.Errorf("approve_subtasks description %q does not describe start", d)
	}
}

// TestProposalToolsDecideStandaloneTasks: the standalone tasks an ask
// filed from the task are decided with its subtasks: every one still
// waiting without subtask_ids, and one by its task's id.
func TestProposalToolsDecideStandaloneTasks(t *testing.T) {
	for _, c := range proposalCases {
		t.Run(c.tool, func(t *testing.T) {
			f, cmds, subs := proposalFixture(t)
			subs.have.Tasks = []route.AgentSubtask{{ID: 4, Subtask: 40, TaskID: 40, State: route.ProposalProposed},
				{ID: 5, Subtask: 50, TaskID: 50, State: route.ProposalRejected}}
			accepted(t, f.call(c.tool, `{}`))
			accepted(t, f.call(c.tool, `{"subtask_ids":[40],"request_id":"one"}`))
			want := []event.Command{
				{Key: "mcp-ask-" + c.tool + "-r1", Task: ownTask, Name: c.command, Proposals: []int64{1, 2, 4}},
				{Key: "mcp-ask-" + c.tool + "-one", Task: ownTask, Name: c.command, Proposals: []int64{4}}}
			if !reflect.DeepEqual(cmds.accepted, want) {
				t.Errorf("commands %+v, want %+v", cmds.accepted, want)
			}
		})
	}
}

// TestProposalToolsRefusals: nothing waiting, a subtask that is no
// proposal of the task (id 0 included, though proposal 2 has no task
// yet), an empty subtask_ids, a subtask named twice, an argument the tool does
// not take and an unread subtask list are refused, and nothing is stored.
func TestProposalToolsRefusals(t *testing.T) {
	for _, c := range proposalCases {
		for _, r := range []struct {
			name, args, want string
			edit             func(*fakeSubtasks)
		}{
			{"nothing waiting", `{}`, "task 7 has no proposed subtask waiting for the owner's go (no-proposals)",
				func(s *fakeSubtasks) { s.have = route.AgentSubtasks{Items: ownProposals.Items[2:]} }},
			{"no proposals at all", `{}`, "task 7 has no proposed subtask waiting for the owner's go (no-proposals)",
				func(s *fakeSubtasks) { s.have = route.AgentSubtasks{} }},
			{"not a proposal", `{"subtask_ids":[9,11]}`, "task 11 is no agent's proposed subtask of task 7", nil},
			{"subtask id zero", `{"subtask_ids":[0]}`, "task 0 is no agent's proposed subtask of task 7", nil},
			{"empty subtask_ids", `{"subtask_ids":[]}`, errNoSubtaskIDs, nil},
			{"named twice", `{"subtask_ids":[9,9]}`, "proposal ids must be positive, each once", nil},
			{"other argument", `{"proposals":[1]}`, `invalid arguments: json: unknown field "proposals"`, nil},
			{"unread", `{}`, "agent subtasks unavailable, retry later",
				func(s *fakeSubtasks) { s.err = errors.New("down") }},
		} {
			f, cmds, subs := proposalFixture(t)
			if r.edit != nil {
				r.edit(subs)
			}
			if got := errorOf(f, c.tool, r.args); got != r.want {
				t.Errorf("%s, %s: %q, want %q", c.tool, r.name, got, r.want)
			}
			if len(cmds.accepted) != 0 {
				t.Errorf("%s, %s: commands %+v, want none", c.tool, r.name, cmds.accepted)
			}
		}
	}
}

// decidedProposals is how many decided proposals waitingProposals puts
// before the waiting ones: they are not counted against one command.
const decidedProposals = 10

// waitingProposals are decidedProposals decided proposals (approved
// and failed, ids 1 to decidedProposals), then n waiting for the
// owner's go.
func waitingProposals(n int) route.AgentSubtasks {
	have := route.AgentSubtasks{Items: make([]route.AgentSubtask, decidedProposals+n)}
	for i := range have.Items {
		state := route.ProposalProposed
		switch {
		case i < decidedProposals/2:
			state = route.ProposalApproved
		case i < decidedProposals:
			state = route.ProposalFailed
		}
		have.Items[i] = route.AgentSubtask{ID: int64(i + 1), State: state}
	}
	return have
}

// TestProposalToolsDecideOneCommandOfWaiting: the omitted subtask_ids
// sends every waiting proposal in one command up to the most one command
// names, and refuses past it, nothing stored, naming the count.
func TestProposalToolsDecideOneCommandOfWaiting(t *testing.T) {
	for _, c := range proposalCases {
		t.Run(c.tool, func(t *testing.T) {
			f, cmds, subs := proposalFixture(t)
			subs.have = waitingProposals(event.MaxProposalsPerCommand)
			accepted(t, f.call(c.tool, `{}`))
			want := make([]int64, event.MaxProposalsPerCommand)
			for i := range want {
				want[i] = int64(decidedProposals + i + 1)
			}
			if len(cmds.accepted) != 1 || !slices.Equal(cmds.accepted[0].Proposals, want) {
				t.Fatalf("commands %+v, want one naming %v", cmds.accepted, want)
			}
			cmds.accepted = nil
			subs.have = waitingProposals(event.MaxProposalsPerCommand + 1)
			refusal := "task 7 has 65 proposed subtasks waiting for the owner's go, more than one call decides (64): " +
				"name them in subtask_ids"
			if got := errorOf(f, c.tool, `{"request_id":"past"}`); got != refusal || len(cmds.accepted) != 0 {
				t.Errorf("past one command: %q, commands %+v; want %q, none", got, cmds.accepted, refusal)
			}
		})
	}
}

// errorOf is the call's refusal, a tool error's or a JSON-RPC error's.
func errorOf(f *fixture, tool, args string) string {
	a := f.rpc("tools/call", `{"name":"`+tool+`","arguments":`+args+`}`)
	if a.Error != nil {
		return a.Error.Message
	}
	return f.callError(tool, args)
}

// TestProposalToolsDecideAnArchivedParent: the go and no-go on the
// proposals of an archived parent are sent, not refused as every other
// owner's command on it is: the parent (8) proposed the
// asked task (7).
func TestProposalToolsDecideAnArchivedParent(t *testing.T) {
	for _, c := range proposalCases {
		t.Run(c.tool, func(t *testing.T) {
			f, cmds, subs := proposalFixture(t)
			f.store.archived = map[int64]bool{7: true, 8: true}
			subs.of = map[int64]route.AgentSubtasks{8: {Items: []route.AgentSubtask{
				{ID: 5, Subtask: ownTask, TaskID: 7, State: route.ProposalProposed}}}}
			if a := accepted(t, f.call(c.tool, `{"task_id":8,"subtask_ids":[7]}`)); a.TaskID != 8 {
				t.Errorf("answer %+v, want task 8", a)
			}
			want := []event.Command{{Key: "mcp-ask-" + c.tool + "-r1", Task: 8, Name: c.command, Proposals: []int64{5}}}
			if !reflect.DeepEqual(cmds.accepted, want) {
				t.Errorf("commands %+v, want %+v", cmds.accepted, want)
			}
			if got := f.callError(ToolCloseTask, `{"task_id":8}`); !strings.HasPrefix(got, "task 8 is archived") {
				t.Errorf("close of the archived parent: %q, want it refused", got)
			}
		})
	}
}

// TestApproveWithStartRefusesAnArchivedParent: a go with start would
// start the archived parent's chain, so it is refused at once, as the
// worker refuses it (task-archived), and no command is stored.
func TestApproveWithStartRefusesAnArchivedParent(t *testing.T) {
	f, cmds, subs := proposalFixture(t)
	f.store.archived = map[int64]bool{8: true}
	subs.of = map[int64]route.AgentSubtasks{8: {Items: []route.AgentSubtask{
		{ID: 5, Subtask: ownTask, TaskID: 7, State: route.ProposalProposed}}}}
	want := "task 8 is archived (read-only): Gordon refuses every command on it but a cancel of a " +
		"run still live and a go or no-go on its agent's subtasks that starts nothing (task-archived)"
	if got := f.callError(ToolApproveSubtasks, `{"task_id":8,"subtask_ids":[7],"start":true}`); got != want {
		t.Errorf("approve with start: %q, want %q", got, want)
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
}

// TestProposalToolsReachAnyTask: the proposals of a task two relations
// away from the asked one (11) are decided; a missing task
// is refused as not found before any proposals are read.
func TestProposalToolsReachAnyTask(t *testing.T) {
	for _, c := range proposalCases {
		t.Run(c.tool, func(t *testing.T) {
			f, cmds, subs := proposalFixture(t)
			subs.of = map[int64]route.AgentSubtasks{11: {Items: []route.AgentSubtask{
				{ID: 6, Subtask: 12, TaskID: 12, State: route.ProposalProposed}}}}
			if a := accepted(t, f.call(c.tool, `{"task_id":11,"subtask_ids":[12]}`)); a.TaskID != 11 {
				t.Errorf("answer %+v, want task 11", a)
			}
			subs.err = errors.New("must not be read")
			if got := f.callError(c.tool, `{"task_id":99}`); got != "task 99 not found" {
				t.Errorf("task 99: %q, want task 99 not found", got)
			}
			want := []event.Command{{Key: "mcp-ask-" + c.tool + "-r1", Task: 11, Name: c.command, Proposals: []int64{6}}}
			if !reflect.DeepEqual(cmds.accepted, want) {
				t.Errorf("commands %+v, want %+v", cmds.accepted, want)
			}
		})
	}
}

// TestProposalToolsNeedAnAskNamingItsAgent: an ask token without its
// agent is refused; a run's task token does not reach them, so an agent
// never decides its own proposals.
func TestProposalToolsNeedAnAskNamingItsAgent(t *testing.T) {
	f, cmds, subs := withSubtasks(t)
	subs.have = ownProposals
	k := keyring(t)
	for _, c := range proposalCases {
		f.token = askToken(t, ownTask)
		if got := f.callError(c.tool, `{}`); got != errNotAsk {
			t.Errorf("%s, ask without agent: %q, want %q", c.tool, got, errNotAsk)
		}
		f.token = k.Mint(ownTask)
		if a := f.rpc("tools/call", `{"name":"`+c.tool+`","arguments":{"subtask_ids":[9]}}`); a.Error == nil ||
			a.Error.Message != "unknown tool: "+c.tool {
			t.Errorf("%s, task token: %+v, want unknown tool", c.tool, a)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
}

// TestProposalToolDefinitions: each tool takes task_id, subtask_ids and
// request_id, approve_subtasks also start, none required; subtask_ids holds 1 to
// event.MaxProposalsPerCommand positive ids; only reject_subtasks is
// destructive; each
// says an archived parent is decided and ends with the owner's command
// note.
func TestProposalToolDefinitions(t *testing.T) {
	for _, c := range proposalCases {
		tl := toolNamed(askToolList, c.tool)
		props := slices.Sorted(maps.Keys(tl.InputSchema["properties"].(map[string]any)))
		if !reflect.DeepEqual(props, c.props) {
			t.Errorf("%s: properties %v, want %v", c.tool, props, c.props)
		}
		if got := tl.InputSchema["required"]; got != nil {
			t.Errorf("%s: required %#v, want none", c.tool, got)
		}
		ids := tl.InputSchema["properties"].(map[string]any)["subtask_ids"].(map[string]any)
		if ids["type"] != "array" || ids["minItems"] != 1 || ids["maxItems"] != event.MaxProposalsPerCommand ||
			!reflect.DeepEqual(ids["items"], map[string]any{"type": "integer", "minimum": 1}) {
			t.Errorf("%s: subtask_ids %v", c.tool, ids)
		}
		if got := tl.Annotations["destructiveHint"]; got != c.destructive {
			t.Errorf("%s: destructiveHint %v, want %v", c.tool, got, c.destructive)
		}
		if !strings.Contains(tl.Description, "An archived parent is decided too.") ||
			!strings.HasSuffix(tl.Description, ownerCommandNote) {
			t.Errorf("%s: description %q", c.tool, tl.Description)
		}
	}
}
