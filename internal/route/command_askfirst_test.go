package route_test

import (
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// askSillage is sillage's ask Session in the ask-first tests.
var askSillage = &profile.AskSession{Name: "ask-sillage", Variant: "claude-fable"}

// TestCommandCreateTaskAskFirst: an ask-first task is a do task, even
// in a project whose default mode is ask, followed by its description
// (its title without one) as an ask-first ask.
func TestCommandCreateTaskAskFirst(t *testing.T) {
	askDefault := route.State{Defaults: &route.ProjectDefaults{Agent: "claude-fable", Mode: "ask"}}
	cases := []struct {
		name    string
		st      route.State
		nt      event.CommandNewTask
		message string
	}{
		{"with a description", sillageDefaults(),
			event.CommandNewTask{Title: "Italian", Description: "let's translate gordon to *italian*", AskFirst: true},
			"let's translate gordon to *italian*"},
		{"without one", sillageDefaults(), event.CommandNewTask{Title: "Italian", AskFirst: true}, "Italian"},
		{"a project defaulting to ask", askDefault, event.CommandNewTask{Title: "Italian", AskFirst: true}, "Italian"},
		{"mode do", sillageDefaults(), event.CommandNewTask{Title: "Italian", Mode: "do", AskFirst: true}, "Italian"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			spec := createSpec(t, askRouter(askSillage).DecideAuthenticated(createCmd(t, "sillage", c.nt), c.st, replay.Ledger{}))
			if spec.Mode != event.NewTaskDo || spec.Then != route.ThenAskFirst || spec.Message != c.message {
				t.Errorf("mode %q then %q message %q, want do %q %q", spec.Mode, spec.Then, spec.Message,
					route.ThenAskFirst, c.message)
			}
		})
	}
}

// TestCommandCreateTaskAskFirstWithoutALane: an ask-first task needs
// its project's ask Session.
func TestCommandCreateTaskAskFirstWithoutALane(t *testing.T) {
	nt := event.CommandNewTask{Title: "Italian", AskFirst: true}
	d := router().DecideAuthenticated(createCmd(t, "sillage", nt), sillageDefaults(), replay.Ledger{})
	if len(d.Families) != 1 || d.Families[0].Outcome != route.Reject || d.Families[0].Reason != route.ReasonAskOff ||
		len(d.Families[0].Actions) != 0 {
		t.Fatalf("decision %+v, want rejected %s with no action", d, route.ReasonAskOff)
	}
}

// TestCommandAskFirstMarksTheSpec: only an ask under event.AskFirstKey
// asks the Session to answer or plan; any other key's ask does not.
func TestCommandAskFirstMarksTheSpec(t *testing.T) {
	r := askRouter(askSillage)
	for _, c := range []struct {
		key  string
		want bool
	}{{event.AskFirstKey, true}, {event.NewTaskStartKey, false}, {cmdKey, false}} {
		t.Run(c.key, func(t *testing.T) {
			_, fd := decideCmd(t, r, event.Command{Key: c.key, Name: event.CommandAsk, Text: "why?"},
				route.State{Task: openTask(nil)}, replay.Ledger{})
			if len(fd.Actions) != 1 {
				t.Fatalf("family %+v, want one ask", fd)
			}
			var spec route.AskSpec
			if err := json.Unmarshal([]byte(fd.Actions[0].Detail), &spec); err != nil {
				t.Fatal(err)
			}
			if spec.AskFirst != c.want || spec.Text != "why?" {
				t.Errorf("spec %+v, want ask-first %v and the text", spec, c.want)
			}
		})
	}
}
