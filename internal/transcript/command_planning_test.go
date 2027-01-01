package transcript

import (
	"encoding/json"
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

// syntheticPlanNow is Gordon's own plan-now c on its synthetic row.
func syntheticPlanNow(t *testing.T, c event.Command) event.Event {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: raw,
		Headers: map[string]string{event.SyntheticHeader: "replan"}})
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// TestReplanEntry: Gordon's re-plan of a moved task repeats the owner's
// text, so its entry is Gordon's command (detail plan-now), not a second
// owner's message; refused (its new project without an ask Session), it
// adds a notice saying why and notes its row, as the owner's plan-now
// would, unlike Gordon's other own commands.
func TestReplanEntry(t *testing.T) {
	cfg := config()
	ev := syntheticPlanNow(t, event.ReplanCommand(taskID, "move-task:task/2077:142:mcp-move_task-r1",
		"Keep the CLI in English."))
	st := route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}
	entry := store.TranscriptEntry{TaskID: taskID, Key: ev.RequestKey, Source: store.SourceGordon,
		Kind: store.KindCommand, Detail: "plan-now"}
	acted := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Act}}}
	if got, want := Of(cfg, ev, st, acted), (store.Transcript{Entries: []store.TranscriptEntry{entry}}); !reflect.DeepEqual(got, want) {
		t.Errorf("acted: got %+v\nwant %+v", got, want)
	}
	refused := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Ignore, Reason: route.ReasonAskOff}}}
	notice := store.TranscriptEntry{TaskID: taskID, Key: ev.RequestKey + "/refused", Source: store.SourceGordon,
		Kind: store.KindNotice, Author: "gordon", Detail: "refused ask-lane-off",
		Body: "plan-now was refused: ask-lane-off"}
	want := store.Transcript{Entries: []store.TranscriptEntry{entry, notice}, Verdict: "refused ask-lane-off"}
	if got := Of(cfg, ev, st, refused); !reflect.DeepEqual(got, want) {
		t.Errorf("refused: got %+v\nwant %+v", got, want)
	}
}

// TestCreatedTaskPlanNowRefusalIsSilent: Gordon's plan-now of a task
// created with it (event.PlanNowKey) still adds no refusal notice.
func TestCreatedTaskPlanNowRefusalIsSilent(t *testing.T) {
	ev := syntheticPlanNow(t, event.Command{Key: event.PlanNowKey, Task: taskID, Name: event.CommandPlanNow})
	refused := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Ignore, Reason: route.ReasonAskOff}}}
	got := Of(config(), ev, route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}, refused)
	if len(got.Entries) != 1 || got.Verdict != "" {
		t.Errorf("transcript %+v, want the command's entry alone", got)
	}
}
