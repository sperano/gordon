package route_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// askRouter is the default router with the sillage project's ask lane on.
func askRouter(a *profile.AskSession) route.Router {
	r := router()
	for i := range r.Config.Projects {
		if r.Config.Projects[i].Name == "sillage" {
			r.Config.Projects[i].AskSession = a
		}
	}
	return r
}

// TestCommandAsk: an ask is one ask-session action on the project's
// Session, carrying the task, its title and the text, whatever the
// task's status, and it changes no status.
func TestCommandAsk(t *testing.T) {
	r := askRouter(&profile.AskSession{Name: "ask-sillage", Variant: "claude-sonnet", TurnTimeoutSeconds: 120})
	task := inBucket("Doing", nil, "claude-opus")
	task.Title = "Fix the chart"
	for _, status := range []string{"", route.StatusRunning, route.StatusReview} {
		t.Run("status "+status, func(t *testing.T) {
			d, fd := decideCmd(t, r, event.Command{Name: event.CommandAsk, Text: "why?"}, route.State{Task: task},
				rowStatus(status, liveRun))
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []string{"ask-session:kelos-session/kelos-agents/ask-sillage:5/" + cmdKey}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Fatalf("actions %v, want %v", got, want)
			}
			var spec route.AskSpec
			if err := json.Unmarshal([]byte(fd.Actions[0].Detail), &spec); err != nil {
				t.Fatal(err)
			}
			wantSpec := route.AskSpec{Task: 5, Project: "sillage", Title: "Fix the chart", Text: "why?",
				Variant: "claude-sonnet", TurnTimeoutSeconds: 120}
			if spec != wantSpec {
				t.Errorf("spec %+v, want %+v", spec, wantSpec)
			}
			if d.StatusChange != nil {
				t.Errorf("status change %+v, want none", *d.StatusChange)
			}
		})
	}
}

// TestCommandAskDefaultTimeout: a Session without a turn timeout gets
// the default one, in seconds.
func TestCommandAskDefaultTimeout(t *testing.T) {
	r := askRouter(&profile.AskSession{Name: "ask-sillage", Variant: "claude-sonnet"})
	_, fd := decideCmd(t, r, event.Command{Name: event.CommandAsk, Text: "why?"},
		route.State{Task: inBucket("To-Do", nil)}, replay.Ledger{})
	var spec route.AskSpec
	if err := json.Unmarshal([]byte(fd.Actions[0].Detail), &spec); err != nil {
		t.Fatal(err)
	}
	if want := int(profile.DefaultAskTurnTimeout.Seconds()); spec.TurnTimeoutSeconds != want {
		t.Errorf("timeout %d, want %d", spec.TurnTimeoutSeconds, want)
	}
}

func TestCommandAskRefusals(t *testing.T) {
	cases := map[string]struct {
		r      route.Router
		task   *event.Task
		reason string
	}{
		"ask lane off":            {askRouter(nil), inBucket("To-Do", nil), route.ReasonAskOff},
		"ask lane off, task done": {askRouter(nil), closed(), route.ReasonAskOff},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d, fd := decideCmd(t, c.r, event.Command{Name: event.CommandAsk, Text: "why?"}, route.State{Task: c.task},
				replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Ignore, c.reason)
			if len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("actions %v, status %+v, want none", keys(fd.Actions), d.StatusChange)
			}
		})
	}
}

// TestCommandAskOnClosedTask: an ask on a closed task (done or won't
// do, whatever its row's status) goes to the project's ask session like
// an open task's, and leaves the task's status alone.
func TestCommandAskOnClosedTask(t *testing.T) {
	r := askRouter(&profile.AskSession{Name: "ask-sillage", Variant: "claude-sonnet"})
	for _, c := range closedCases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, r, event.Command{Name: event.CommandAsk, Text: "what were the manual steps?"},
				route.State{Task: c.task}, rowStatus(c.status))
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []string{"ask-session:kelos-session/kelos-agents/ask-sillage:5/" + cmdKey}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Fatalf("actions %v, want %v", got, want)
			}
			var spec route.AskSpec
			if err := json.Unmarshal([]byte(fd.Actions[0].Detail), &spec); err != nil {
				t.Fatal(err)
			}
			if spec.Text != "what were the manual steps?" || spec.Task != 5 {
				t.Errorf("spec %+v, want task 5 with the owner's text", spec)
			}
			if d.StatusChange != nil {
				t.Errorf("status change %+v, want none: the task stays closed", *d.StatusChange)
			}
		})
	}
}
