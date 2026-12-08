package transcript

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// branchEvent is a parsed create-task of nt in project gordon.
func branchEvent(t *testing.T, nt event.CommandNewTask) event.Event {
	t.Helper()
	raw, err := json.Marshal(event.Command{Key: "web-b1", Name: event.CommandCreateTask, Project: "gordon", NewTask: &nt})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := event.ParseCommand(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// branched is a task branched from entry 31 of task 40's thread.
func branched() event.CommandNewTask {
	return event.CommandNewTask{Title: "Cover the backoff cap", BranchedFrom: 31, Relations: []event.CommandRelation{
		{Kind: event.RelationBlockedBy, Other: 41}, {Kind: event.RelationParent, Other: 40}}}
}

// TestBranchEntry: a create-task branched from a message is a command in
// its parent's thread, its ref naming the message's entry.
func TestBranchEntry(t *testing.T) {
	acted := route.Decision{Families: []route.FamilyDecision{{Family: run.TaskCommand, Outcome: route.Act}}}
	got := Of(config(), branchEvent(t, branched()), route.State{}, acted)
	want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: 40, Key: "command/project/gordon/web-b1",
		Source: store.SourceGordon, Kind: store.KindCommand, Detail: "create-task", Ref: "entry/31",
		Body: "Cover the backoff cap"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// TestBranchRefusalNotice: a branch the decision refused says why in the
// parent's thread, keyed by the command.
func TestBranchRefusalNotice(t *testing.T) {
	cfg := config()
	refused := route.Decision{Families: []route.FamilyDecision{{Family: run.TaskCommand, Outcome: route.Reject,
		Reason: route.ReasonUnknownAgent}}}
	got := Of(cfg, branchEvent(t, branched()), route.State{}, refused)
	want := store.TranscriptEntry{TaskID: 40, Key: "command/project/gordon/web-b1/refused", Source: store.SourceGordon,
		Kind: store.KindNotice, Author: cfg.Policy.VikunjaServiceUser, Detail: "refused unknown-agent",
		Body: "create-task was refused: unknown-agent"}
	if len(got.Entries) != 2 || !reflect.DeepEqual(got.Entries[1], want) {
		t.Fatalf("got %+v\nwant the command and %+v", got.Entries, want)
	}
}

// TestCreateTaskThatIsNoBranchAddsNothing: a task created from the form
// or the quick-add line has no thread yet.
func TestCreateTaskThatIsNoBranchAddsNothing(t *testing.T) {
	plain := branched()
	plain.BranchedFrom = 0
	for name, nt := range map[string]event.CommandNewTask{"with a parent": plain, "alone": {Title: "T"}} {
		t.Run(name, func(t *testing.T) {
			if got := Of(config(), branchEvent(t, nt), route.State{}, route.Decision{}); len(got.Entries) != 0 {
				t.Fatalf("entries %+v, want none", got.Entries)
			}
		})
	}
}

func TestCreatedBranch(t *testing.T) {
	got := CreatedBranch(40, "command/project/gordon/web-b1", 77, " Cover the backoff cap ")
	want := store.TranscriptEntry{TaskID: 40, Key: "command/project/gordon/web-b1/created", Source: store.SourceGordon,
		Kind: store.KindSubtaskEvent, Detail: "branched", Ref: "task/77", Body: "Cover the backoff cap"}
	if got != want {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}
