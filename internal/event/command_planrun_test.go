package event_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// planRunRequest and its key: `printf '%s' web-abc | sha256sum` starts
// with these 32 hex digits.
const (
	planRunRequest = "web-abc"
	planRunKey     = "gordon-plan-run-a9423c4f462b3c586710ae46391f8bc1"
)

func TestPlanRunCommand(t *testing.T) {
	got := event.PlanRunCommand(5, planRunRequest, "now")
	want := event.Command{Key: planRunKey, Task: 5, Name: event.CommandPlanRun, PlanRequest: planRunRequest, Text: "now"}
	if got.Key != want.Key || got.Task != want.Task || got.Name != want.Name || got.PlanRequest != want.PlanRequest ||
		got.Text != want.Text {
		t.Fatalf("PlanRunCommand = %+v, want %+v", got, want)
	}
	if again := event.PlanRunCommand(5, planRunRequest, "other"); again.Key != got.Key {
		t.Errorf("same request's key %q, want %q", again.Key, got.Key)
	}
	if other := event.PlanRunCommand(5, "web-def", ""); other.Key == got.Key {
		t.Errorf("another request has the key %q too", other.Key)
	}
}

func TestValidatePlanRun(t *testing.T) {
	good := event.PlanRunCommand(5, planRunRequest, "")
	with := func(f func(*event.Command)) event.Command {
		c := good
		f(&c)
		return c
	}
	cases := []struct {
		name string
		c    event.Command
		want string
	}{
		{"without text", good, ""},
		{"with text", event.PlanRunCommand(5, planRunRequest, "now"), ""},
		{"no request", with(func(c *event.Command) { c.PlanRequest = "" }),
			"malformed delivery: plan-run's plan_request must be a planning request's key"},
		{"invalid request", with(func(c *event.Command) { c.PlanRequest = "a b" }),
			"malformed delivery: plan-run's plan_request must be a planning request's key"},
		{"no task", with(func(c *event.Command) { c.Task = 0 }),
			"malformed delivery: task must be a positive task id"},
		{"negative task", with(func(c *event.Command) { c.Task = -1 }),
			"malformed delivery: task must be a positive task id"},
		{"an agent", with(func(c *event.Command) { c.Agent = "claude" }),
			"malformed delivery: plan-run takes only its plan request and optional text"},
		{"text over the bound", with(func(c *event.Command) { c.Text = strings.Repeat("x", event.MaxAskText+1) }),
			"malformed delivery: text is over 16384 bytes"},
		{"a plan request on an ask", event.Command{Key: "k", Task: 5, Name: event.CommandAsk, Text: "q",
			PlanRequest: planRunRequest}, "malformed delivery: only plan-run and move take a plan request"},
		{"a plan request on a plan-now", event.Command{Key: "k", Task: 5, Name: event.CommandPlanNow,
			PlanRequest: planRunRequest}, "malformed delivery: only plan-run and move take a plan request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.c.Validate()
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case c.want != "" && (!errors.Is(err, event.ErrMalformed) || err.Error() != c.want):
				t.Fatalf("error %v, want %q", err, c.want)
			}
		})
	}
}

// TestPlanRunOnlyOnGordonsRow: a plan-run parses from a synthetic row
// alone.
func TestPlanRunOnlyOnGordonsRow(t *testing.T) {
	body, err := json.Marshal(event.PlanRunCommand(5, planRunRequest, "now"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{"Gordon's row", map[string]string{event.SyntheticHeader: "plan-run"}, ""},
		{"owner's row", nil, "malformed delivery: only Gordon hands a planning request to a run"},
		{"agent's row", map[string]string{event.AgentCommandHeader: "mcp"},
			"malformed delivery: only Gordon hands a planning request to a run"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: body, Headers: c.headers})
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case c.want != "" && (!errors.Is(err, event.ErrMalformed) || err.Error() != c.want):
				t.Fatalf("error %v, want %q", err, c.want)
			}
		})
	}
}

func TestAdmitClientCommandRefusesPlanRun(t *testing.T) {
	err := event.AdmitClientCommand(event.PlanRunCommand(5, planRunRequest, ""))
	if !errors.Is(err, event.RefusedAgentCommand) {
		t.Fatalf("err %v, want %v", err, event.RefusedAgentCommand)
	}
}
