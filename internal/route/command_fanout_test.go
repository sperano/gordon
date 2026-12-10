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

// fanOutRouter is askRouter with further fan-out sessions on sillage.
func fanOutRouter(extra ...profile.AskSession) route.Router {
	r := askRouter(&profile.AskSession{Name: "ask-sillage", Variant: "claude-sonnet", TurnTimeoutSeconds: 120})
	for i := range r.Config.Projects {
		if r.Config.Projects[i].Name == "sillage" {
			r.Config.Projects[i].FanOutSessions = extra
		}
	}
	return r
}

// TestCommandFanOut pins the fan-out: one ask-session action per
// Session, the ask session's first, each on its own target and so its
// own key, each spec naming its Session's agent (the reply's author),
// the same text; no status change (the task's own run, if any, is not
// a responder here).
func TestCommandFanOut(t *testing.T) {
	r := fanOutRouter(profile.AskSession{Name: "ask-sillage-gpt", Variant: "gpt-sol"})
	task := inBucket("Doing", nil, "claude-opus")
	d, fd := decideCmd(t, r, event.Command{Name: event.CommandFanOut, Text: "which way?"}, route.State{Task: task},
		rowStatus(route.StatusRunning, liveRun))
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	want := []string{"ask-session:kelos-session/kelos-agents/ask-sillage:5/" + cmdKey,
		"ask-session:kelos-session/kelos-agents/ask-sillage-gpt:5/" + cmdKey}
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Fatalf("actions %v, want %v", got, want)
	}
	var variants []string
	for _, a := range fd.Actions {
		var spec route.AskSpec
		if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil {
			t.Fatal(err)
		}
		if spec.Text != "which way?" || spec.Task != 5 {
			t.Errorf("spec %+v", spec)
		}
		variants = append(variants, spec.Variant)
	}
	if !slices.Equal(variants, []string{"claude-sonnet", "gpt-sol"}) {
		t.Errorf("variants %v", variants)
	}
	if d.StatusChange != nil {
		t.Errorf("status change %+v, want none", *d.StatusChange)
	}
}

// TestCommandFanOutRefusals: a project with one Session (or none)
// refuses a fan-out by its reason, closed task or not; an ask on a
// project with fan-out sessions still goes to its ask session alone.
func TestCommandFanOutRefusals(t *testing.T) {
	gpt := profile.AskSession{Name: "ask-sillage-gpt", Variant: "gpt-sol"}
	cases := map[string]struct {
		r      route.Router
		task   *event.Task
		reason string
	}{
		"one session":            {fanOutRouter(), inBucket("To-Do", nil), route.ReasonFanOutOff},
		"no session":             {askRouter(nil), inBucket("To-Do", nil), route.ReasonFanOutOff},
		"one session, task done": {fanOutRouter(), closed(), route.ReasonFanOutOff},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d, fd := decideCmd(t, c.r, event.Command{Name: event.CommandFanOut, Text: "x"}, route.State{Task: c.task},
				replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Ignore, c.reason)
			if len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("actions %v, status %+v, want none", keys(fd.Actions), d.StatusChange)
			}
		})
	}
	_, fd := decideCmd(t, fanOutRouter(gpt), event.Command{Name: event.CommandAsk, Text: "x"},
		route.State{Task: inBucket("To-Do", nil)}, replay.Ledger{})
	if got := keys(fd.Actions); !slices.Equal(got, []string{"ask-session:kelos-session/kelos-agents/ask-sillage:5/" + cmdKey}) {
		t.Errorf("ask actions %v, want the ask session alone", got)
	}
}

// TestCommandFanOutOnClosedTask: a fan-out on a closed task (done or
// won't do) goes to every ask Session like an open task's, and leaves
// the task's status alone.
func TestCommandFanOutOnClosedTask(t *testing.T) {
	r := fanOutRouter(profile.AskSession{Name: "ask-sillage-gpt", Variant: "gpt-sol"})
	for _, c := range closedCases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, r, event.Command{Name: event.CommandFanOut, Text: "which way?"},
				route.State{Task: c.task}, rowStatus(c.status))
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []string{"ask-session:kelos-session/kelos-agents/ask-sillage:5/" + cmdKey,
				"ask-session:kelos-session/kelos-agents/ask-sillage-gpt:5/" + cmdKey}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Fatalf("actions %v, want %v", got, want)
			}
			if d.StatusChange != nil {
				t.Errorf("status change %+v, want none: the task stays closed", *d.StatusChange)
			}
		})
	}
}
