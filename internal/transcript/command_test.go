package transcript

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

func commandEvent(t *testing.T, c event.Command) event.Event {
	t.Helper()
	c.Key, c.Task = "k-1", taskID
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := event.ParseCommand(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func TestCommandEntry(t *testing.T) {
	ev := commandEvent(t, event.Command{Name: event.CommandStart, Agent: "claude-opus"})
	got := Of(config(), ev, route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}})
	want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: "command/task/2077/k-1",
		Source: store.SourceGordon, Kind: store.KindCommand, Detail: "start claude-opus"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// TestAskEntry: an ask or a fan-out is the owner's message, its text the
// body, once (each Session's reply is its own entry).
func TestAskEntry(t *testing.T) {
	for _, name := range event.MessageCommands {
		ev := commandEvent(t, event.Command{Name: name, Text: "why **this**?"})
		cfg := config()
		got := Of(cfg, ev, route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}})
		want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: "command/task/2077/k-1",
			Source: store.SourceGordon, Kind: store.KindOwnerMessage, Author: cfg.Policy.VikunjaOwner,
			Detail: string(name), Body: "why **this**?"}}}
		if want.Entries[0].Author == "" {
			t.Fatal("the test configuration has no owner")
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: got %+v\nwant %+v", name, got, want)
		}
	}
}

// TestCommandEntryNeedsAConfiguredFreshTask: the command names no
// project, so an unread task or one of another project adds nothing.
func TestCommandEntryNeedsAConfiguredFreshTask(t *testing.T) {
	ev := commandEvent(t, event.Command{Name: event.CommandCancel})
	for name, st := range map[string]route.State{
		"unread":       {},
		"unconfigured": {Task: &event.Task{ID: taskID, ProjectID: 999}},
		"another task": {Task: &event.Task{ID: taskID + 1, ProjectID: projectID}},
	} {
		if got := Of(config(), ev, st); len(got.Entries) != 0 {
			t.Errorf("%s: %+v, want nothing", name, got)
		}
	}
}

func TestCommandDetail(t *testing.T) {
	cases := map[string]event.Command{
		"close":                         {Name: event.CommandClose},
		"start gpt-sol":                 {Name: event.CommandStart, Agent: "gpt-sol"},
		"start claude-opus chain 12":    {Name: event.CommandStart, Agent: "claude-opus", Chain: 12},
		"set-relation blocked_by 12":    {Name: event.CommandSetRelation, Relation: &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 12}},
		"set-relation remove related 3": {Name: event.CommandSetRelation, Relation: &event.CommandRelation{Kind: event.RelationRelated, Other: 3, Remove: true}},
		"set-flag local on":             {Name: event.CommandSetFlag, Flag: &event.CommandFlag{Name: event.FlagLocal, Set: true}},
		"set-fix-suggestions off":       {Name: event.CommandSetFixSuggestions, FixSuggestions: new(false)},
		"set-fix-suggestions on":        {Name: event.CommandSetFixSuggestions, FixSuggestions: new(true)},
		"retract":                       {Name: event.CommandRetract},
		"ask":                           {Name: event.CommandAsk, Text: "why?"},
		"retract comment 9001":          {Name: event.CommandRetract, Comment: 9001},
		"set-flag manual_steps off":     {Name: event.CommandSetFlag, Flag: &event.CommandFlag{Name: event.FlagManualSteps}},
		"comment":                       {Name: event.CommandComment, Text: "private reply"},
		"create-subtask":                {Name: event.CommandCreateSubtask, Subtask: &event.CommandSubtask{Title: "T"}},
	}
	for want, c := range cases {
		if got := CommandDetail(c); got != want {
			t.Errorf("CommandDetail(%+v) = %q, want %q", c, got, want)
		}
	}
}
