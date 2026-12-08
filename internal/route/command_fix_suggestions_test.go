package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestCommandSetFixSuggestions: the owner's command sets the task's flag
// off or on through the store, one write per command, and changes no
// status.
func TestCommandSetFixSuggestions(t *testing.T) {
	for _, c := range []struct {
		on    bool
		value string
	}{{false, action.FlagOff}, {true, action.FlagOn}} {
		on := c.on
		d, fd := decideCmd(t, router(), event.Command{Name: event.CommandSetFixSuggestions, FixSuggestions: &on},
			route.State{Task: inBucket("Doing", nil)}, replay.Ledger{})
		expectFamily(t, fd, run.TaskCommand, route.Act, "")
		want := []action.Action{{Key: "set-fix-suggestions:vikunja/task/5:" + c.value + ":" + cmdKey,
			Kind: action.SetFixSuggestions, Target: "vikunja/task/5", Value: c.value}}
		if !slices.Equal(fd.Actions, want) {
			t.Errorf("actions %+v, want %+v", fd.Actions, want)
		}
		if d.StatusChange != nil {
			t.Errorf("status change %+v, want none", d.StatusChange)
		}
	}
}

func TestCommandSetFixSuggestionsOnceByRequest(t *testing.T) {
	on := true
	led := replay.Ledger{Requests: []string{"command/task/5/" + cmdKey}}
	d, _ := decideCmd(t, router(), event.Command{Name: event.CommandSetFixSuggestions, FixSuggestions: &on},
		route.State{Task: inBucket("Doing", nil)}, led)
	if d.Outcome != route.Duplicate || d.Reason != route.ReasonRequestHandled {
		t.Errorf("decision %s/%s, want a handled request's duplicate", d.Outcome, d.Reason)
	}
}
