package mcp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// storedCommand is an inbox row of fakeRequests, by delivery key.
type storedCommand struct {
	key string
	p   store.CommandProgress
}

// fakeRequests serves stored commands' progress as the store does: the
// first stored (rows, in inbox id order) of the rows under the keys
// asked, whatever the keys' order; it records each read's keys.
type fakeRequests struct {
	rows  []storedCommand
	err   error
	asked [][]string
}

func (f *fakeRequests) CommandProgress(_ context.Context, keys []string) (store.CommandProgress, bool, error) {
	f.asked = append(f.asked, keys)
	if f.err != nil {
		return store.CommandProgress{}, false, f.err
	}
	for _, r := range f.rows {
		if slices.Contains(keys, r.key) {
			p := r.p
			p.DeliveryKey = r.key
			return p, true, nil
		}
	}
	return store.CommandProgress{}, false, nil
}

// withRequests is the task token's fixture reading requests from reqs.
func withRequests(t *testing.T, reqs RequestStatusReader) *fixture {
	t.Helper()
	f := newFixture(t)
	f.server = New(keyring(t), Reads{Store: f.store, Asks: liveAsks(), Requests: reqs}, "abc123",
		func(tool, result string) { f.observed = append(f.observed, tool+"/"+result) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	return f
}

// ownMoveKey is the delivery key of the own task's move_task r1.
const ownMoveKey = "command/task/7/mcp-move_task-r1"

func pending() store.CommandProgress {
	return store.CommandProgress{CommandStatus: store.CommandStatus{State: store.InboxPending}}
}

func decided(note string, open, failed int, failure string) store.CommandProgress {
	return store.CommandProgress{CommandStatus: store.CommandStatus{State: store.InboxDone, Note: note},
		OpenActions: open, FailedActions: failed, Failure: failure}
}

// TestGetRequestStatusStates: a write not decided yet is queued, one
// decided whose writes are not all made applying, one refused or
// unchanged by its decision says why, one whose row or action Gordon
// gave up on failed (dead-lettered without a reason), and one made done.
func TestGetRequestStatusStates(t *testing.T) {
	for _, c := range []struct {
		name string
		p    store.CommandProgress
		want string
	}{
		{"queued", pending(), `"status":"queued"`},
		{"applying", decided("", 1, 0, ""), `"status":"applying"`},
		{"done", decided("", 0, 0, ""), `"status":"done"`},
		{"refused", decided("refused pr-open", 0, 0, ""), `"status":"refused","reason":"pr-open"`},
		{"unchanged", decided("unchanged relation-set", 0, 0, ""), `"status":"unchanged","reason":"relation-set"`},
		{"action failed", decided("", 0, 1, "permanent: 404"), `"status":"failed","reason":"permanent: 404"`},
		{"action failed, open ones too", decided("", 1, 1, "permanent: 404"),
			`"status":"failed","reason":"permanent: 404"`},
		{"action failed, no reason", decided("", 0, 1, " "), `"status":"failed","reason":"dead-lettered"`},
		{"row dead-lettered", store.CommandProgress{CommandStatus: store.CommandStatus{State: store.InboxFailed,
			Note: "state-unavailable"}}, `"status":"failed","reason":"state-unavailable"`},
		{"row dead-lettered, no reason", store.CommandProgress{CommandStatus: store.CommandStatus{
			State: store.InboxFailed}}, `"status":"failed","reason":"dead-lettered"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			reqs := &fakeRequests{rows: []storedCommand{{ownMoveKey, c.p}}}
			f := withRequests(t, reqs)
			r := f.call(ToolGetRequestStatus, `{"tool":"move_task","request_id":"r1"}`)
			want := `{"task_id":7,"tool":"move_task","request_id":"r1",` + c.want + `}`
			if r.IsError || string(r.StructuredContent) != want {
				t.Fatalf("answer %s, want %s", r.StructuredContent, want)
			}
			checkLastObserved(t, f, ToolGetRequestStatus, ResultOK)
		})
	}
}

// TestGetRequestStatusReadsTheNamedTasksKeys: the request is looked up
// on the task task_id names (a related one by its Gordon id), as an
// agent's write and as an ask's command for the owner, in that order.
func TestGetRequestStatusReadsTheNamedTasksKeys(t *testing.T) {
	ask := "command/task/9/mcp-ask-start_task-m1"
	reqs := &fakeRequests{rows: []storedCommand{{ask, decided("refused task-done", 0, 0, "")}}}
	f := withRequests(t, reqs)
	r := f.call(ToolGetRequestStatus, `{"task_id":9,"tool":"start_task","request_id":"m1"}`)
	want := `{"task_id":9,"tool":"start_task","request_id":"m1","status":"refused","reason":"task-done"}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("answer %s, want %s", r.StructuredContent, want)
	}
	keys := [][]string{{"command/task/9/mcp-start_task-m1", ask}}
	if !reflect.DeepEqual(reqs.asked, keys) {
		t.Fatalf("asked %v, want %v", reqs.asked, keys)
	}
}

// TestGetRequestStatusReadsTheFirstStoredRequest: when an ask's command
// for the owner and an agent's write share a tool and request_id on the
// task, the answer is the one stored first, the ask's here, though the
// agent's key is asked first.
func TestGetRequestStatusReadsTheFirstStoredRequest(t *testing.T) {
	reqs := &fakeRequests{rows: []storedCommand{
		{"command/task/9/mcp-ask-start_task-m1", decided("refused task-done", 0, 0, "")},
		{"command/task/9/mcp-start_task-m1", decided("", 0, 0, "")}}}
	f := withRequests(t, reqs)
	r := f.call(ToolGetRequestStatus, `{"task_id":9,"tool":"start_task","request_id":"m1"}`)
	want := `{"task_id":9,"tool":"start_task","request_id":"m1","status":"refused","reason":"task-done"}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("answer %s, want %s", r.StructuredContent, want)
	}
}

// TestGetRequestStatusRefusesCreateTask: create_task's requests are
// keyed by project, not task, so the tool refuses them, nothing read,
// and every identity's instructions say so.
func TestGetRequestStatusRefusesCreateTask(t *testing.T) {
	want := "get_request_status does not read create_task requests: the task appears in list_relations or " +
		"search_tasks once created"
	for _, ask := range []bool{false, true} {
		reqs := &fakeRequests{}
		f := withRequests(t, reqs)
		if ask {
			f.token = askToken(t, ownTask)
		}
		a := f.rpc("tools/call", `{"name":"get_request_status","arguments":{"tool":"create_task","request_id":"r1"}}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != want || len(reqs.asked) != 0 {
			t.Fatalf("ask %v: error %+v, asked %v; want %q, no read", ask, a.Error, reqs.asked, want)
		}
	}
	for name, text := range map[string]string{"workstation": workstationInstructions, "ask": askInstructions,
		"global chat": globalChatInstructions} {
		if !strings.Contains(text, "get_request_status reads what became of any write except create_task") {
			t.Errorf("%s instructions do not exclude create_task from get_request_status", name)
		}
	}
}

// TestGetRequestStatusFailures: a request never stored is not found, a
// failed read and a server without the reader unavailable, and a task
// out of scope refused before any read.
func TestGetRequestStatusFailures(t *testing.T) {
	for _, c := range []struct {
		name, args, want, result string
		reqs                     RequestStatusReader
		reads                    int
	}{
		{"never stored", `{"tool":"move_task","request_id":"r9"}`, `no move_task request "r9" on task 7`,
			ResultNotFound, &fakeRequests{}, 1},
		{"read fails", `{"tool":"move_task","request_id":"r1"}`, "request status unavailable, retry later",
			ResultUnavailable, &fakeRequests{err: errors.New("db down")}, 1},
		{"no reader", `{"tool":"move_task","request_id":"r1"}`, "request status unavailable here",
			ResultUnavailable, nil, 0},
		{"out of scope", `{"task_id":10,"tool":"move_task","request_id":"r1"}`,
			"task 10 is neither your task nor directly related to it", ResultRefused, &fakeRequests{}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := withRequests(t, c.reqs)
			if got := f.callError(ToolGetRequestStatus, c.args); got != c.want {
				t.Errorf("error %q, want %q", got, c.want)
			}
			checkLastObserved(t, f, ToolGetRequestStatus, c.result)
			if fr, ok := c.reqs.(*fakeRequests); ok && len(fr.asked) != c.reads {
				t.Errorf("reads %v, want %d", fr.asked, c.reads)
			}
		})
	}
}

// TestGetRequestStatusRefusesBadArguments: a missing or malformed tool
// or request_id is a protocol error, nothing read.
func TestGetRequestStatusRefusesBadArguments(t *testing.T) {
	toolErr := "tool must be 1 to 64 characters of a-z _"
	idErr := "request_id must be 1 to 64 characters of A-Z a-z 0-9 . _ : ~ -"
	for _, c := range []struct{ name, args, want string }{
		{"no tool", `{"request_id":"r1"}`, toolErr},
		{"tool with a separator", `{"tool":"move-task","request_id":"r1"}`, toolErr},
		{"no request_id", `{"tool":"move_task"}`, idErr},
		{"request_id with a slash", `{"tool":"move_task","request_id":"a/b"}`, idErr},
		{"tool too long", `{"tool":"` + strings.Repeat("a", maxToolNameLength+1) + `","request_id":"r1"}`, toolErr},
		{"request_id too long", `{"tool":"move_task","request_id":"` + strings.Repeat("r", MaxRequestIDLength+1) +
			`"}`, idErr},
	} {
		t.Run(c.name, func(t *testing.T) {
			reqs := &fakeRequests{}
			f := withRequests(t, reqs)
			a := f.rpc("tools/call", `{"name":"get_request_status","arguments":`+c.args+`}`)
			if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != c.want {
				t.Errorf("error %+v, want %q", a.Error, c.want)
			}
			if len(reqs.asked) != 0 {
				t.Errorf("asked %v, want no read", reqs.asked)
			}
		})
	}
}

// TestGetRequestStatusReadsLongestArguments: a tool and a request_id
// of the longest length allowed are read.
func TestGetRequestStatusReadsLongestArguments(t *testing.T) {
	tool, id := strings.Repeat("a", maxToolNameLength), strings.Repeat("r", MaxRequestIDLength)
	reqs := &fakeRequests{}
	f := withRequests(t, reqs)
	f.call(ToolGetRequestStatus, `{"tool":"`+tool+`","request_id":"`+id+`"}`)
	keys := [][]string{{"command/task/7/mcp-" + tool + "-" + id, "command/task/7/mcp-ask-" + tool + "-" + id}}
	if !reflect.DeepEqual(reqs.asked, keys) {
		t.Fatalf("asked %v, want %v", reqs.asked, keys)
	}
}

// globalChatRequests is the global chat's fixture with an inbox and
// requests read from reqs.
func globalChatRequests(t *testing.T, reqs *fakeRequests) (*fixture, *fakeCommands) {
	t.Helper()
	f, cmds := globalChatWriter(t)
	f.server.reads.Requests = reqs
	return f, cmds
}

// TestGlobalChatMovesATaskItDoesNotOwn: the global chat's move_task
// moves the task task_id names, a task no agent of it created, and says
// so in its description; its answer points at get_request_status.
func TestGlobalChatMovesATaskItDoesNotOwn(t *testing.T) {
	f, cmds := globalChatRequests(t, &fakeRequests{})
	got := accepted(t, f.call(ToolMoveTask, `{"task_id":30,"project":"dummy"}`))
	if got != (Accepted{TaskID: 30, RequestID: "r1", Note: moveNote}) {
		t.Errorf("answer %+v", got)
	}
	want := []event.Command{{Key: "mcp-move_task-r1", Task: 30, Name: event.CommandMove, Project: "dummy"}}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Errorf("accepted %+v, want %+v", cmds.accepted, want)
	}
	desc := toolNamed(globalChatToolList, ToolMoveTask).Description
	if desc != "Move the task task_id names, any task, to another configured project (a misfiled task). "+
		"Waits for the task's live runs to end; refused while its pull request is open. Queued: read what became "+
		"of it with get_request_status." {
		t.Errorf("description %q", desc)
	}
	if task := toolNamed(toolList, ToolMoveTask).Description; task == desc {
		t.Errorf("the task token's move_task describes the named task: %q", task)
	}
}

// TestGlobalChatReadsADelayedMove: a move answered queued reads queued
// until Gordon decides it, applying until its action is made, then
// done: the case of a move the chat read back before Gordon made it.
func TestGlobalChatReadsADelayedMove(t *testing.T) {
	const key = "command/task/30/mcp-move_task-r1"
	reqs := &fakeRequests{rows: []storedCommand{{key, pending()}}}
	f, _ := globalChatRequests(t, reqs)
	accepted(t, f.call(ToolMoveTask, `{"task_id":30,"project":"dummy"}`))
	args := `{"task_id":30,"tool":"move_task","request_id":"r1"}`
	for _, step := range []struct {
		p    store.CommandProgress
		want string
	}{{pending(), "queued"}, {decided("", 1, 0, ""), "applying"}, {decided("", 0, 0, ""), "done"}} {
		reqs.rows[0].p = step.p
		r := f.call(ToolGetRequestStatus, args)
		want := `{"task_id":30,"tool":"move_task","request_id":"r1","status":"` + step.want + `"}`
		if r.IsError || string(r.StructuredContent) != want {
			t.Fatalf("answer %s, want %s", r.StructuredContent, want)
		}
	}
}

// TestGlobalChatReadsARefusedMove: a move Gordon refused reads refused
// with the decision's reason.
func TestGlobalChatReadsARefusedMove(t *testing.T) {
	reqs := &fakeRequests{rows: []storedCommand{
		{"command/task/30/mcp-move_task-r1", decided("refused pr-open", 0, 0, "")}}}
	f, _ := globalChatRequests(t, reqs)
	accepted(t, f.call(ToolMoveTask, `{"task_id":30,"project":"dummy"}`))
	r := f.call(ToolGetRequestStatus, `{"task_id":30,"tool":"move_task","request_id":"r1"}`)
	want := `{"task_id":30,"tool":"move_task","request_id":"r1","status":"refused","reason":"pr-open"}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("answer %s, want %s", r.StructuredContent, want)
	}
}

// TestGlobalChatRequestStatusTakesNoFreshRequestID: get_request_status
// names another call's request_id, so a call without one is refused,
// never given a fresh one as a write is.
func TestGlobalChatRequestStatusTakesNoFreshRequestID(t *testing.T) {
	reqs := &fakeRequests{}
	f, _ := globalChatRequests(t, reqs)
	a := f.rpc("tools/call", `{"name":"get_request_status","arguments":{"task_id":30,"tool":"move_task"}}`)
	want := "request_id must be 1 to 64 characters of A-Z a-z 0-9 . _ : ~ -"
	if a.Error == nil || a.Error.Message != want || len(reqs.asked) != 0 {
		t.Fatalf("error %+v, asked %v; want %q, no read", a.Error, reqs.asked, want)
	}
	if !takesRequestID[ToolMoveTask] || takesRequestID[ToolGetRequestStatus] {
		t.Errorf("takesRequestID move_task %v, get_request_status %v", takesRequestID[ToolMoveTask],
			takesRequestID[ToolGetRequestStatus])
	}
}
