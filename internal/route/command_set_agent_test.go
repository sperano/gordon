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

// setAgent is the owner's set-agent command naming agent.
func setAgent(agent string) event.Command {
	return event.Command{Name: event.CommandSetAgent, Agent: agent}
}

// TestCommandSetAgent: the owner's command makes the agent the task's
// one agent through one set-agent action per command, whether the task
// has another agent, none, or two; it changes no status.
func TestCommandSetAgent(t *testing.T) {
	for _, c := range []struct {
		name      string
		assignees []string
	}{
		{"another agent", []string{"claude-opus"}},
		{"no agent", []string{"eric"}},
		{"two agents", []string{"claude-opus", "claude-sonnet"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), setAgent("claude-sonnet"),
				route.State{Task: inBucket("To-Do", nil, c.assignees...)}, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []action.Action{{Key: "set-agent:vikunja/task/5:claude-sonnet:" + cmdKey,
				Kind: action.SetAgent, Target: "vikunja/task/5", Value: "claude-sonnet"}}
			if !slices.Equal(fd.Actions, want) {
				t.Errorf("actions %+v, want %+v", fd.Actions, want)
			}
			if d.StatusChange != nil || len(d.Requeue) != 0 {
				t.Errorf("status change %+v, requeue %+v, want none", d.StatusChange, d.Requeue)
			}
		})
	}
}

// TestCommandSetAgentRefusals: a set-agent writes nothing on a done
// task, a no-agent one, one whose agent run is live, or when the agent
// is the task's one agent already; an unknown agent is rejected.
func TestCommandSetAgentRefusals(t *testing.T) {
	live := replay.Ledger{Runs: []route.RunRecord{liveRun}}
	for _, c := range []struct {
		name    string
		agent   string
		task    *event.Task
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"unknown agent", "eric", inBucket("To-Do", nil, "claude-opus"), replay.Ledger{}, route.Reject,
			route.ReasonUnknownAgent},
		{"done", "claude-sonnet", &event.Task{ID: 5, ProjectID: 136, Done: true, Assignees: []string{"claude-opus"}},
			replay.Ledger{}, route.Ignore, route.ReasonTaskDone},
		{"no-agent label", "claude-sonnet", inBucket("To-Do", []string{"no-agent"}), replay.Ledger{}, route.Ignore,
			route.ReasonNoAgentLabel},
		{"live run", "claude-sonnet", inBucket("Doing", nil, "claude-opus"), live, route.Ignore,
			route.ReasonRunActive},
		{"same agent", "claude-opus", inBucket("To-Do", nil, "eric", "claude-opus"), replay.Ledger{},
			route.Duplicate, route.ReasonAgentSet},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), setAgent(c.agent), route.State{Task: c.task}, c.led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("decision %+v writes", d)
			}
		})
	}
}
