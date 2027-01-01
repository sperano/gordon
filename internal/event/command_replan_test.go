package event_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestReplanCommand: a re-plan is a plan-now carrying the owner's text,
// keyed by a digest of its move-task action's key: the same move gives
// the same key, another move another, and the command validates.
func TestReplanCommand(t *testing.T) {
	const move = "move-task:task/5:142:mcp-move_task-r1"
	c := event.ReplanCommand(5, move, "Keep it small.")
	want := event.Command{Key: "gordon-replan-db4c3e6188e749cdad2da17b7a6b7987", Task: 5,
		Name: event.CommandPlanNow, Text: "Keep it small."}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("command %+v, want %+v", c, want)
	}
	if again := event.ReplanCommand(5, move, ""); again.Key != c.Key {
		t.Errorf("same move keyed %q, then %q", c.Key, again.Key)
	}
	if other := event.ReplanCommand(5, move+"2", "Keep it small."); other.Key == c.Key {
		t.Errorf("two moves share the key %q", c.Key)
	}
	if err := c.Validate(); err != nil {
		t.Errorf("refused: %v", err)
	}
	if !event.IsReplanKey(c.Key) || event.IsReplanKey(event.PlanNowKey) || event.IsReplanKey("web-r1") {
		t.Errorf("IsReplanKey does not tell the re-plan's key alone")
	}
}

// TestMovePlanRequestOnlyFromAnAgent: a move carrying a planning request
// parses from an agent's row (its planning Session's, through Gordon's
// MCP server) alone; the owner's and Gordon's rows are refused it, and
// take a move without one.
func TestMovePlanRequestOnlyFromAnAgent(t *testing.T) {
	agent := map[string]string{event.AgentCommandHeader: "mcp"}
	gordon := map[string]string{event.SyntheticHeader: "replan"}
	web := map[string]string{event.WebCommandHeader: "web"}
	const refused = "only a planning Session's move takes a plan request"
	for _, c := range []struct {
		name    string
		key     string
		request string
		headers map[string]string
		want    string
	}{
		{"agent's", event.AgentKeyPrefix + "move_task-r1", "web-r1", agent, ""},
		{"owner's", "k", "web-r1", nil, refused},
		{"web app's", "web-k", "web-r1", web, refused},
		{"Gordon's", "gordon-k", "web-r1", gordon, refused},
		{"owner's without a request", "k", "", nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			body, err := json.Marshal(event.Command{Key: c.key, Task: 5, Name: event.CommandMove, Project: "dummy",
				PlanRequest: c.request})
			if err != nil {
				t.Fatal(err)
			}
			ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: body, Headers: c.headers})
			switch {
			case c.want == "" && (err != nil || ev.Command.PlanRequest != c.request):
				t.Fatalf("event %+v, %v; want the move", ev.Command, err)
			case c.want != "" && (!errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("error %v, want %q", err, c.want)
			}
		})
	}
}
