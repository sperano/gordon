package transcript

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// TestRelationMirrorEntry: a set-relation that acted is recorded on both
// tasks it relates, the other task's entry naming the inverse relation
// back to the command's task.
func TestRelationMirrorEntry(t *testing.T) {
	st := route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}
	acted := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Act}}}
	cases := []struct {
		rel           event.CommandRelation
		own, mirrored string
	}{
		{event.CommandRelation{Kind: event.RelationBlockedBy, Other: 12}, "set-relation blocked_by 12",
			"set-relation blocking 2077"},
		{event.CommandRelation{Kind: event.RelationBlocking, Other: 12}, "set-relation blocking 12",
			"set-relation blocked_by 2077"},
		{event.CommandRelation{Kind: event.RelationParent, Other: 12}, "set-relation parent 12",
			"set-relation subtask 2077"},
		{event.CommandRelation{Kind: event.RelationSubtask, Other: 12}, "set-relation subtask 12",
			"set-relation parent 2077"},
		{event.CommandRelation{Kind: event.RelationRelated, Other: 12, Remove: true},
			"set-relation remove related 12", "set-relation remove related 2077"},
	}
	for _, c := range cases {
		rel := c.rel
		got := Of(config(), commandEvent(t, event.Command{Name: event.CommandSetRelation, Relation: &rel}), st, acted)
		want := store.Transcript{Entries: []store.TranscriptEntry{
			{TaskID: taskID, Key: "command/task/2077/k-1", Source: store.SourceGordon, Kind: store.KindCommand,
				Detail: c.own},
			{TaskID: 12, Key: "command/task/2077/k-1/other", Source: store.SourceGordon, Kind: store.KindCommand,
				Detail: c.mirrored},
		}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v\nwant %+v", c.own, got, want)
		}
	}
}

// TestRelationMirrorOnlyWhenActed: a set-relation refused (a cycle) or
// changing nothing (already set) is recorded on its own task only.
func TestRelationMirrorOnlyWhenActed(t *testing.T) {
	st := route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}
	for _, dec := range []route.Decision{
		{Families: []route.FamilyDecision{{Outcome: route.Ignore, Reason: route.ReasonRelationCycle}}},
		{Families: []route.FamilyDecision{{Outcome: route.Duplicate, Reason: route.ReasonRelationSet}}},
	} {
		ev := commandEvent(t, event.Command{Name: event.CommandSetRelation,
			Relation: &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 12}})
		got := Of(config(), ev, st, dec)
		for _, e := range got.Entries {
			if e.TaskID != taskID {
				t.Errorf("%s: entry %+v on another task", dec.Families[0].Reason, e)
			}
		}
		if len(got.Entries) != 2 || got.Entries[1].Kind != store.KindNotice {
			t.Errorf("%s: entries %+v, want the command and its notice", dec.Families[0].Reason, got.Entries)
		}
	}
}
