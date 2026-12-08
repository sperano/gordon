package graph_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// TestCommandOutcome: what the task's transcript says of the command
// stored under a key: nothing yet, its entry, or its refusal notice with
// the decision's reason.
func TestCommandOutcome(t *testing.T) {
	const key = "command/task/1001/web-k"
	entry := store.TranscriptRecord{ID: 1, Kind: store.KindCommand, Detail: "set-relation blocked_by 1002", Key: key}
	notice := func(detail string) store.TranscriptRecord {
		return store.TranscriptRecord{ID: 2, Kind: store.KindNotice, Detail: detail, Key: key + "/refused"}
	}
	other := store.TranscriptRecord{ID: 3, Kind: store.KindCommand, Key: "command/task/1001/web-other"}
	cases := map[string]struct {
		entries []store.TranscriptRecord
		want    string
	}{
		"not decided":   {[]store.TranscriptRecord{other}, `{"state":"WAITING","unchanged":false,"reason":null}`},
		"recorded":      {[]store.TranscriptRecord{entry}, `{"state":"RECORDED","unchanged":false,"reason":null}`},
		"refused":       {[]store.TranscriptRecord{entry, notice("refused relation-cycle")}, `{"state":"REFUSED","unchanged":false,"reason":"relation-cycle"}`},
		"unchanged":     {[]store.TranscriptRecord{entry, notice("unchanged relation-set")}, `{"state":"REFUSED","unchanged":true,"reason":"relation-set"}`},
		"a bare reason": {[]store.TranscriptRecord{notice("ignore")}, `{"state":"REFUSED","unchanged":false,"reason":"ignore"}`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := commandStore()
			s.Entries = map[int64][]store.TranscriptRecord{1: c.entries}
			wantData(t, run(t, s, `{ commandOutcome(id: 1, key: "k") { state unchanged reason } }`), `{"commandOutcome":`+c.want+`}`)
		})
	}
}

func TestCommandOutcomeRefusals(t *testing.T) {
	wantError(t, run(t, commandStore(), `{ commandOutcome(id: 9, key: "k") { state } }`), "no such task", `null`)
	wantError(t, run(t, commandStore(), `{ commandOutcome(id: 1, key: "a b") { state } }`),
		"key must be 1 to 124 characters of A-Z a-z 0-9 . _ : ~ -", `null`)
	s := commandStore()
	s.Fail = map[string]error{"EntriesByKey": errors.New("down")}
	if a := run(t, s, `{ commandOutcome(id: 1, key: "k") { state } }`); len(a.Errors) != 1 {
		t.Fatalf("errors %q, want the read's failure", a.messages())
	}
}

// TestCommandOutcomeFromItsRow: a command the transcript holds nothing
// of (on a task no configured project holds, dead-lettered) is answered
// by its stored row.
func TestCommandOutcomeFromItsRow(t *testing.T) {
	const key = "command/task/1001/web-k"
	cases := map[string]struct {
		status *store.CommandStatus
		want   string
	}{
		"not stored":    {nil, `{"state":"WAITING","unchanged":false,"reason":null}`},
		"pending":       {&store.CommandStatus{State: store.InboxPending}, `{"state":"WAITING","unchanged":false,"reason":null}`},
		"decided":       {&store.CommandStatus{State: store.InboxDone}, `{"state":"RECORDED","unchanged":false,"reason":null}`},
		"refused":       {&store.CommandStatus{State: store.InboxDone, Note: "refused project-not-configured"}, `{"state":"REFUSED","unchanged":false,"reason":"project-not-configured"}`},
		"unchanged":     {&store.CommandStatus{State: store.InboxDone, Note: "unchanged task-done"}, `{"state":"REFUSED","unchanged":true,"reason":"task-done"}`},
		"dead-lettered": {&store.CommandStatus{State: store.InboxFailed, Note: "state-unavailable: down"}, `{"state":"FAILED","unchanged":false,"reason":"state-unavailable: down"}`},
		"no reason":     {&store.CommandStatus{State: store.InboxFailed}, `{"state":"FAILED","unchanged":false,"reason":"dead-lettered"}`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := commandStore()
			if c.status != nil {
				s.Statuses = map[string]store.CommandStatus{key: *c.status}
			}
			wantData(t, run(t, s, `{ commandOutcome(id: 1, key: "k") { state unchanged reason } }`), `{"commandOutcome":`+c.want+`}`)
		})
	}
}

// TestCommandOutcomePrefersTheTranscript: an entry answers before the
// row is read.
func TestCommandOutcomePrefersTheTranscript(t *testing.T) {
	const key = "command/task/1001/web-k"
	s := commandStore()
	s.Entries = map[int64][]store.TranscriptRecord{1: {{ID: 1, Kind: store.KindCommand, Key: key}}}
	s.Statuses = map[string]store.CommandStatus{key: {State: store.InboxDone, Note: "refused x"}}
	wantData(t, run(t, s, `{ commandOutcome(id: 1, key: "k") { state } }`), `{"commandOutcome":{"state":"RECORDED"}}`)
	if s.Reads["CommandStatus"] != 0 {
		t.Errorf("row read %d times, want none", s.Reads["CommandStatus"])
	}
	s.Entries = nil
	s.Fail = map[string]error{"CommandStatus": errors.New("down")}
	if a := run(t, s, `{ commandOutcome(id: 1, key: "k") { state } }`); len(a.Errors) != 1 {
		t.Fatalf("errors %q, want the row read's failure", a.messages())
	}
}

// TestCreateTaskOutcome: a createTask waits until its task is created,
// or says why it was not.
func TestCreateTaskOutcome(t *testing.T) {
	const key = "command/project/gordon/web-k"
	cases := map[string]struct {
		status *store.CommandStatus
		want   string
	}{
		"not stored":    {nil, `{"state":"WAITING","unchanged":false,"reason":null}`},
		"pending":       {&store.CommandStatus{State: store.InboxPending}, `{"state":"WAITING","unchanged":false,"reason":null}`},
		"being created": {&store.CommandStatus{State: store.InboxDone}, `{"state":"WAITING","unchanged":false,"reason":null}`},
		"created":       {&store.CommandStatus{State: store.InboxDone, Note: store.NoteCreated}, `{"state":"RECORDED","unchanged":false,"reason":null}`},
		"refused":       {&store.CommandStatus{State: store.InboxDone, Note: "refused unknown-agent"}, `{"state":"REFUSED","unchanged":false,"reason":"unknown-agent"}`},
		"not created":   {&store.CommandStatus{State: store.InboxDone, Note: "failed no Vikunja user"}, `{"state":"FAILED","unchanged":false,"reason":"no Vikunja user"}`},
		"failed bare":   {&store.CommandStatus{State: store.InboxDone, Note: store.NoteFailed}, `{"state":"FAILED","unchanged":false,"reason":"dead-lettered"}`},
		"dead-lettered": {&store.CommandStatus{State: store.InboxFailed, Note: "store-unavailable: x"}, `{"state":"FAILED","unchanged":false,"reason":"store-unavailable: x"}`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := settingsStore()
			if c.status != nil {
				s.Statuses = map[string]store.CommandStatus{key: *c.status}
			}
			wantData(t, run(t, s, `{ createTaskOutcome(project: "gordon", key: "k") { state unchanged reason } }`),
				`{"createTaskOutcome":`+c.want+`}`)
		})
	}
}

func TestCreateTaskOutcomeRefusals(t *testing.T) {
	wantError(t, run(t, settingsStore(), `{ createTaskOutcome(project: "nowhere", key: "k") { state } }`), "no such project", `null`)
	wantError(t, run(t, settingsStore(), `{ createTaskOutcome(project: "gordon", key: "a b") { state } }`),
		"key must be 1 to 124 characters of A-Z a-z 0-9 . _ : ~ -", `null`)
	s := settingsStore()
	s.Fail = map[string]error{"CommandStatus": errors.New("down")}
	if a := run(t, s, `{ createTaskOutcome(project: "gordon", key: "k") { state } }`); len(a.Errors) != 1 {
		t.Fatalf("errors %q, want the read's failure", a.messages())
	}
}

// branchStore is settingsStore with entry 31 in task 1's thread and
// entry 32 in task 2's.
func branchStore() *graphtest.Store {
	s := settingsStore()
	s.Entries = map[int64][]store.TranscriptRecord{1: {{ID: 31, Kind: store.KindOwnerMessage}}, 2: {{ID: 32, Kind: store.KindComment}}}
	return s
}

// TestCreateTaskStoresItsBranch: branchedFrom is stored with the task,
// once the entry is found in the thread of the task's one parent.
func TestCreateTaskStoresItsBranch(t *testing.T) {
	s := branchStore()
	wantData(t, run(t, s, `mutation { createTask(project: "gordon", key: "b1", title: "Cover the cap",
		fields: {branchedFrom: 31, relations: [{kind: RELATED, other: 2}, {kind: PARENT, other: 1}]}) { duplicate } }`),
		`{"createTask":{"duplicate":false}}`)
	want := &event.CommandNewTask{Title: "Cover the cap", BranchedFrom: 31, Relations: []event.CommandRelation{
		{Kind: event.RelationRelated, Other: 1002}, {Kind: event.RelationParent, Other: 1001}}}
	if len(s.Commands) != 1 || !reflect.DeepEqual(s.Commands[0].NewTask, want) {
		t.Fatalf("commands %+v, want %+v", s.Commands, want)
	}
}

func TestCreateTaskBranchRefusals(t *testing.T) {
	const notInThread = "bad command: branchedFrom is no entry of the parent's thread"
	const oneParent = "bad command: a task branched from a message has one parent, the message's task"
	cases := map[string]struct{ fields, want string }{
		"no such entry":           {`{branchedFrom: 99, relations: [{kind: PARENT, other: 1}]}`, notInThread},
		"another thread's entry":  {`{branchedFrom: 32, relations: [{kind: PARENT, other: 1}]}`, notInThread},
		"no parent":               {`{branchedFrom: 31}`, oneParent},
		"the task as its subtask": {`{branchedFrom: 31, relations: [{kind: SUBTASK, other: 1}]}`, oneParent},
		"two parents":             {`{branchedFrom: 31, relations: [{kind: PARENT, other: 1}, {kind: PARENT, other: 2}]}`, oneParent},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := branchStore()
			wantError(t, run(t, s, `mutation { createTask(project: "gordon", key: "k", title: "T", fields: `+c.fields+`) { project } }`),
				c.want, `null`)
			if len(s.Commands) != 0 {
				t.Errorf("commands %+v, want none", s.Commands)
			}
		})
	}
	s := branchStore()
	s.Fail = map[string]error{"EntryTask": errors.New("down")}
	a := run(t, s, `mutation { createTask(project: "gordon", key: "k", title: "T", fields: {branchedFrom: 31, relations: [{kind: PARENT, other: 1}]}) { project } }`)
	if len(a.Errors) != 1 || len(s.Commands) != 0 {
		t.Fatalf("errors %q, commands %+v; want the read's failure and nothing stored", a.messages(), s.Commands)
	}
}
