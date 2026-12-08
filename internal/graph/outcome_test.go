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
