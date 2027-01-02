package mcp

import (
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// earlierKey is the inbox key of the own task's earlier create_task
// "a", filed in gordon; vigieKey, of its "v", filed in vigie.
const (
	earlierKey = "command/project/gordon/mcp-create_task-7-a"
	vigieKey   = "command/project/vigie/mcp-create_task-7-v"
)

// withDeps is withCreateTask reading requests from reqs, with the
// configured projects gordon and vigie listed.
func withDeps(t *testing.T, reqs RequestStatusReader) (*fixture, *fakeCommands) {
	t.Helper()
	f, cmds := withCommands(t)
	reads := Reads{Store: f.store, Asks: liveAsks(), Commands: cmds, Requests: reqs,
		ProjectNames: []string{"gordon", "vigie"},
		Projects:     func(name string) bool { return name == "gordon" || name == "vigie" }}
	next := f.server.newRequestID
	f.server = New(keyring(t), reads, "abc123", func(string, string) {}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.server.newRequestID = next
	return f, cmds
}

// earlier is an inbox holding the earlier create_tasks a (pending) and
// v (applying).
func earlier() *fakeRequests {
	return &fakeRequests{rows: []storedCommand{{earlierKey, pending()}, {vigieKey, decided("", 1, 0, "")}}}
}

// TestCreateTaskBlockedByAndBlocking: blocked_by and blocking relate
// the new task to Gordon ids (the own task's project's, or related) and
// to the tasks of earlier create_tasks by request_id, in any configured
// project, in the same create-task as its relation to the own task.
func TestCreateTaskBlockedByAndBlocking(t *testing.T) {
	reqs := earlier()
	f, cmds := withDeps(t, reqs)
	got := createdTask(t, f.call(ToolCreateTask, `{"title":"Step 2","request_id":"b",`+
		`"blocked_by":[8,"a"],"blocking":[11,"v"]}`))
	if got != (CreatedTask{Project: "gordon", RequestID: "b", Note: relatedTaskNote}) {
		t.Errorf("answer %+v", got)
	}
	want := &event.CommandNewTask{Title: "Step 2", Mode: event.NewTaskDo,
		Relations: []event.CommandRelation{{Kind: event.RelationRelated, Other: ownTask},
			{Kind: event.RelationBlockedBy, Other: 8}, {Kind: event.RelationBlocking, Other: 11}},
		RequestRelations: []event.CommandRequestRelation{
			{Kind: event.RelationBlockedBy, Project: "gordon", Key: "mcp-create_task-7-a"},
			{Kind: event.RelationBlocking, Project: "vigie", Key: "mcp-create_task-7-v"}}}
	if len(cmds.accepted) != 1 || !reflect.DeepEqual(cmds.accepted[0].NewTask, want) {
		t.Fatalf("accepted %+v, want %+v", cmds.accepted, want)
	}
	wantKeys := []string{earlierKey, "command/project/gordon/mcp-create_task-7-a", "command/project/vigie/mcp-create_task-7-a"}
	if !reflect.DeepEqual(reqs.asked[0], wantKeys) {
		t.Errorf("looked a up under %v, want %v", reqs.asked[0], wantKeys)
	}
}

// TestCreateTaskRefusesBadDependencies: a malformed, repeated or
// self-naming item of blocked_by or blocking is invalid params; an
// unknown or unreachable id, an unknown request_id or one whose
// create_task made no task is refused; nothing is queued.
func TestCreateTaskRefusesBadDependencies(t *testing.T) {
	reqs := &fakeRequests{rows: []storedCommand{{earlierKey, pending()},
		{"command/project/gordon/mcp-create_task-7-no", decided("refused unknown-agent", 0, 0, "")},
		{"command/project/gordon/mcp-create_task-7-dead", decided("", 0, 1, "task row: boom")},
		{"command/project/gordon/mcp-create_task-7-same", decided("unchanged already-exists", 0, 0, "")}}}
	f, cmds := withDeps(t, reqs)
	invalids := map[string]string{
		`"blocked_by":[0]`:                "task 0 in blocked_by: want a positive Gordon task id or a request_id of 1 to 64 characters of A-Z a-z 0-9 . _ : ~ -",
		`"blocking":["a b"]`:              `request_id "a b" in blocking: want a positive Gordon task id or a request_id of 1 to 64 characters of A-Z a-z 0-9 . _ : ~ -`,
		`"blocked_by":[8],"blocking":[8]`: "task 8 is listed twice in blocked_by and blocking",
		`"blocked_by":["a","a"]`:          `request_id "a" is listed twice in blocked_by and blocking`,
		`"blocked_by":["self"]`:           `request_id "self" is this call's own: a task cannot wait for itself`,
		`"blocking":[7]`:                  "task 7 is your task: relation says how the new task stands to it",
		`"blocked_by":[true]`:             "invalid arguments: " + errRefType.Error(),
		`"blocking":[""]`:                 `request_id "" in blocking: want a positive Gordon task id or a request_id of 1 to 64 characters of A-Z a-z 0-9 . _ : ~ -`,
	}
	for args, want := range invalids {
		a := f.rpc("tools/call", `{"name":"create_task","arguments":{"title":"T","request_id":"self",`+args+`}}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != want {
			t.Errorf("%s: %+v, want %q", args, a.Error, want)
		}
	}
	refused := map[string]string{
		`"blocked_by":[99]`:     "task 99 is neither in your task's project nor related to it",
		`"blocked_by":[10]`:     "task 10 is neither in your task's project nor related to it",
		`"blocking":[12]`:       "task 12 is neither in your task's project nor related to it",
		`"blocked_by":["gone"]`: `no create_task of yours has request_id "gone"`,
		`"blocked_by":["no"]`:   `create_task request_id "no" made no task (refused unknown-agent): file it again, or leave it out`,
		`"blocking":["dead"]`:   `create_task request_id "dead" made no task (failed task row: boom): file it again, or leave it out`,
		`"blocked_by":["same"]`: `create_task request_id "same" made no task (unchanged already-exists): file it again, or leave it out`,
	}
	for args, want := range refused {
		if got := f.callError(ToolCreateTask, `{"title":"T",`+args+`}`); got != want {
			t.Errorf("%s: %q, want %q", args, got, want)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Fatalf("accepted %+v, want none", cmds.accepted)
	}
}

// TestCreateTaskRequestLookupUnavailable: without a request reader, or
// when its read fails, a request_id in blocked_by answers unavailable;
// a Gordon id needs no request reader.
func TestCreateTaskRequestLookupUnavailable(t *testing.T) {
	f, cmds := withDeps(t, nil)
	if got := f.callError(ToolCreateTask, `{"title":"T","blocked_by":["a"]}`); got != "request status unavailable here" {
		t.Errorf("no reader: %q", got)
	}
	createdTask(t, f.call(ToolCreateTask, `{"title":"T","blocked_by":[8]}`))
	if len(cmds.accepted) != 1 {
		t.Fatalf("accepted %+v, want the Gordon id's", cmds.accepted)
	}
	f, _ = withDeps(t, &fakeRequests{err: errors.New("db down")})
	if got := f.callError(ToolCreateTask, `{"title":"T","blocked_by":["a"]}`); got != "request status unavailable, retry later" {
		t.Errorf("failed read: %q", got)
	}
}

// TestAskCreateTaskReachesAnyTask: an ask's blocked_by names any
// existing task, in any project; an unknown one is not found.
func TestAskCreateTaskReachesAnyTask(t *testing.T) {
	f, cmds := withDeps(t, earlier())
	f.token = askToken(t, ownTask)
	createdTask(t, f.call(ToolCreateTask, `{"title":"T","blocked_by":[10,12]}`))
	if len(cmds.accepted) != 1 || !reflect.DeepEqual(cmds.accepted[0].NewTask.Relations, []event.CommandRelation{
		{Kind: event.RelationRelated, Other: ownTask}, {Kind: event.RelationBlockedBy, Other: 10},
		{Kind: event.RelationBlockedBy, Other: 12}}) {
		t.Fatalf("accepted %+v", cmds.accepted)
	}
	if got := f.callError(ToolCreateTask, `{"title":"T","blocked_by":[99]}`); got != "task 99 not found" {
		t.Errorf("unknown: %q", got)
	}
}

// TestPlanningCreateTaskReachesRelatedTasksOnly: a planning request's
// blocked_by names only a task already related to the asked one, as its
// set_relation does.
func TestPlanningCreateTaskReachesRelatedTasksOnly(t *testing.T) {
	f, _, cmds := planningFixture(t)
	createdTask(t, f.call(ToolCreateTask, `{"title":"T","blocked_by":[8]}`))
	want := "a planning request relates its task only to a task already related to it, as one create_task " +
		"filed is once list_relations shows it: task 10 is not"
	if got := f.callError(ToolCreateTask, `{"title":"T","blocked_by":[10]}`); got != want {
		t.Errorf("unrelated: %q, want %q", got, want)
	}
	if len(cmds.accepted) != 1 {
		t.Fatalf("accepted %+v, want the related one's", cmds.accepted)
	}
}

// TestWorkstationTasklessCreateTaskDependencies: without task_id, a
// workstation agent's blocked_by names any existing task and its own
// earlier taskless create_tasks (filer 0); an unknown id is not found.
func TestWorkstationTasklessCreateTaskDependencies(t *testing.T) {
	f, cmds := workstationFixture(t)
	reqs := &fakeRequests{rows: []storedCommand{{"command/project/vigie/mcp-create_task-0-first", pending()}}}
	f.server.reads.Requests, f.server.reads.ProjectNames = reqs, []string{"gordon", "vigie"}
	got := createdTask(t, f.call(ToolCreateTask, `{"project":"gordon","title":"T","blocked_by":[10,"first"]}`))
	if want := "Queued: Gordon creates the task in the project's backlog shortly, related to no task but those " +
		"blocked_by and blocking list; nothing starts it but the owner."; got.Note != want {
		t.Errorf("note %q, want %q", got.Note, want)
	}
	want := &event.CommandNewTask{Title: "T", Mode: event.NewTaskDo,
		Relations: []event.CommandRelation{{Kind: event.RelationBlockedBy, Other: 10}},
		RequestRelations: []event.CommandRequestRelation{
			{Kind: event.RelationBlockedBy, Project: "vigie", Key: "mcp-create_task-0-first"}}}
	if len(cmds.accepted) != 1 || !reflect.DeepEqual(cmds.accepted[0].NewTask, want) {
		t.Fatalf("accepted %+v, want %+v", cmds.accepted, want)
	}
	if got := f.callError(ToolCreateTask, `{"project":"gordon","title":"T","blocking":[99]}`); got != "task 99 not found" {
		t.Errorf("unknown: %q", got)
	}
}

// TestCreateTaskDependencySchema: create_task offers blocked_by and
// blocking, optional lists of Gordon ids or request ids.
func TestCreateTaskDependencySchema(t *testing.T) {
	props := toolNamed(toolList, ToolCreateTask).InputSchema["properties"].(map[string]any)
	for _, name := range []string{"blocked_by", "blocking"} {
		p, ok := props[name].(map[string]any)
		if !ok || p["type"] != "array" || p["maxItems"] != event.MaxNewTaskRelations-1 {
			t.Fatalf("%s: %v", name, props[name])
		}
		items := p["items"].(map[string]any)["anyOf"].([]any)
		if items[0].(map[string]any)["type"] != "integer" || items[1].(map[string]any)["type"] != "string" {
			t.Errorf("%s items %v, want an integer or a string", name, items)
		}
	}
}

// TestCommandProject: the project of a create-task's delivery key.
func TestCommandProject(t *testing.T) {
	if got := commandProject(vigieKey, "mcp-create_task-7-v"); got != "vigie" {
		t.Errorf("commandProject = %q, want vigie", got)
	}
}

// refs is a JSON list of the request ids r<first> on, n of them, each
// stored in reqs as a pending create_task of the own task.
func refs(reqs *fakeRequests, first, n int) string {
	items := make([]string, n)
	for i := range items {
		id := "r" + strconv.Itoa(first+i)
		items[i] = strconv.Quote(id)
		reqs.rows = append(reqs.rows, storedCommand{"command/project/gordon/mcp-create_task-7-" + id, pending()})
	}
	return "[" + strings.Join(items, ",") + "]"
}

// TestCreateTaskRefsCap: blocked_by and blocking together take
// MaxCreateTaskRefs items, the own relation making the new task's last;
// one more is invalid params before any item is read.
func TestCreateTaskRefsCap(t *testing.T) {
	reqs := &fakeRequests{}
	f, cmds := withDeps(t, reqs)
	half := MaxCreateTaskRefs / 2
	blockedBy, blocking := refs(reqs, 0, half), refs(reqs, half, MaxCreateTaskRefs-half)
	createdTask(t, f.call(ToolCreateTask, `{"title":"T","blocked_by":`+blockedBy+`,"blocking":`+blocking+`}`))
	if n := len(cmds.accepted); n != 1 ||
		len(cmds.accepted[0].NewTask.Relations)+len(cmds.accepted[0].NewTask.RequestRelations) != event.MaxNewTaskRelations {
		t.Fatalf("accepted %+v, want one with %d relations", cmds.accepted, event.MaxNewTaskRelations)
	}
	reqs.asked = nil
	a := f.rpc("tools/call", `{"name":"create_task","arguments":{"title":"T","blocked_by":`+blockedBy+
		`,"blocking":`+refs(reqs, half, MaxCreateTaskRefs-half+1)+`}}`)
	want := "blocked_by and blocking list 16 items together: at most 15"
	if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != want {
		t.Errorf("one too many: %+v, want %q", a.Error, want)
	}
	if len(reqs.asked) != 0 {
		t.Errorf("looked up %v, want nothing", reqs.asked)
	}
}

// TestCreateTaskReplayOutlivesItsBlocker: a create_task replayed under
// its request_id answers as a duplicate once stored, though the earlier
// create_task it names has since made no task; a new call naming that
// one is refused.
func TestCreateTaskReplayOutlivesItsBlocker(t *testing.T) {
	laterKey := "command/project/gordon/mcp-create_task-7-later"
	reqs := &fakeRequests{rows: []storedCommand{{laterKey, pending()}}}
	f, cmds := withDeps(t, reqs)
	args := `{"title":"T","request_id":"b","blocked_by":["later"]}`
	createdTask(t, f.call(ToolCreateTask, args))
	reqs.rows = []storedCommand{{laterKey, decided("refused unknown-agent", 0, 0, "")},
		{"command/project/gordon/mcp-create_task-7-b", decided("", 1, 0, "")}}
	got := createdTask(t, f.call(ToolCreateTask, args))
	if got != (CreatedTask{Project: "gordon", RequestID: "b", Duplicate: true, Note: relatedTaskNote}) {
		t.Errorf("replay %+v, want a duplicate", got)
	}
	want := `create_task request_id "later" made no task (refused unknown-agent): file it again, or leave it out`
	if got := f.callError(ToolCreateTask, `{"title":"T","request_id":"c","blocked_by":["later"]}`); got != want {
		t.Errorf("new call %q, want %q", got, want)
	}
	if len(cmds.accepted) != 1 {
		t.Fatalf("accepted %+v, want the first call's only", cmds.accepted)
	}
}

// TestCreateTaskReplayLookupUnavailable: when the read of a refused
// call's own stored request fails, the call answers unavailable.
func TestCreateTaskReplayLookupUnavailable(t *testing.T) {
	f, _ := withDeps(t, &fakeRequests{err: errors.New("db down")})
	got := f.callError(ToolCreateTask, `{"title":"T","request_id":"b","blocked_by":[99]}`)
	if got != "request status unavailable, retry later" {
		t.Errorf("failed read: %q", got)
	}
}

// TestWorkstationTasklessReplayOutlivesItsBlocker: a taskless create_task
// replayed under its request_id answers as a duplicate once stored,
// though the earlier taskless create_task it names has since made no
// task; a new call naming that one is refused.
func TestWorkstationTasklessReplayOutlivesItsBlocker(t *testing.T) {
	f, cmds := workstationFixture(t)
	laterKey := "command/project/vigie/mcp-create_task-0-later"
	reqs := &fakeRequests{rows: []storedCommand{{laterKey, pending()}}}
	f.server.reads.Requests, f.server.reads.ProjectNames = reqs, []string{"gordon", "vigie"}
	args := `{"project":"gordon","title":"T","request_id":"b","blocked_by":["later"]}`
	createdTask(t, f.call(ToolCreateTask, args))
	reqs.rows = []storedCommand{{laterKey, decided("refused unknown-agent", 0, 0, "")},
		{"command/project/gordon/mcp-create_task-0-b", decided("", 1, 0, "")}}
	got := createdTask(t, f.call(ToolCreateTask, args))
	if got != (CreatedTask{Project: "gordon", RequestID: "b", Duplicate: true, Note: unrelatedTaskNote}) {
		t.Errorf("replay %+v, want a duplicate", got)
	}
	want := `create_task request_id "later" made no task (refused unknown-agent): file it again, or leave it out`
	args = `{"project":"gordon","title":"T","request_id":"c","blocked_by":["later"]}`
	if got := f.callError(ToolCreateTask, args); got != want {
		t.Errorf("new call %q, want %q", got, want)
	}
	if len(cmds.accepted) != 1 {
		t.Fatalf("accepted %+v, want the first call's only", cmds.accepted)
	}
}
