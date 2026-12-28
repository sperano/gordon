package transcript

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// TestPlanNowEntry: a plan-now with the owner's text is the owner's
// message (detail plan-now, body the text); without a text, and a
// cancel-planning, are command entries.
func TestPlanNowEntry(t *testing.T) {
	cfg := config()
	acted := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Act}}}
	base := store.TranscriptEntry{TaskID: taskID, Key: "command/task/2077/k-1", Source: store.SourceGordon}
	message := base
	message.Kind, message.Author, message.Detail, message.Body = store.KindOwnerMessage, cfg.Policy.Owner, "plan-now",
		"Keep the CLI in English."
	plain, cancel := base, base
	plain.Kind, plain.Detail = store.KindCommand, "plan-now"
	cancel.Kind, cancel.Detail = store.KindCommand, "cancel-planning"
	for _, c := range []struct {
		cmd  event.Command
		want store.TranscriptEntry
	}{
		{event.Command{Name: event.CommandPlanNow, Text: "Keep the CLI in English."}, message},
		{event.Command{Name: event.CommandPlanNow}, plain},
		{event.Command{Name: event.CommandCancelPlanning}, cancel},
	} {
		got := Of(cfg, commandEvent(t, c.cmd), route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}, acted)
		if want := (store.Transcript{Entries: []store.TranscriptEntry{c.want}}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s %q: got %+v\nwant %+v", c.cmd.Name, c.cmd.Text, got, want)
		}
	}
}
