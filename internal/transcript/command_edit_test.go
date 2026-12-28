package transcript

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// TestEditEntry: an agent's edit is a command entry naming the fields it
// changed, its author the agent that changed them.
func TestEditEntry(t *testing.T) {
	high := event.PriorityHigh
	ev := commandEvent(t, event.Command{Name: event.CommandEdit, Author: "workstation-claude",
		Edit: &event.CommandEditFields{Priority: &high}})
	got := Of(config(), ev, route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}, route.Decision{})
	want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: "command/task/2077/k-1",
		Source: store.SourceGordon, Kind: store.KindCommand, Author: "workstation-claude", Detail: "edit priority high"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// TestEditDetail: an edit's detail names its title and description, and
// its mode, agent, effort (default for none) and priority with their
// values, in the tool's order.
func TestEditDetail(t *testing.T) {
	s := func(v string) *string { return &v }
	for want, e := range map[string]event.CommandEditFields{
		"edit title description": {Title: s("secret title"), Description: s("body")},
		"edit mode do agent claude-opus effort default priority none": {Mode: s("do"), Agent: s("claude-opus"),
			Effort: s(""), Priority: s("none")},
		"edit effort xhigh": {Effort: s("xhigh")},
	} {
		if got := CommandDetail(event.Command{Name: event.CommandEdit, Edit: &e}); got != want {
			t.Errorf("CommandDetail(%+v) = %q, want %q", e, got, want)
		}
	}
}
