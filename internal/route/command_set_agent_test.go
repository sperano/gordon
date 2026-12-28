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
// has another agent, none, two, or already that one (an earlier
// set-agent may still be queued); it changes no status.
func TestCommandSetAgent(t *testing.T) {
	for _, c := range []struct {
		name      string
		assignees []string
	}{
		{"another agent", []string{"claude-opus"}},
		{"no agent", []string{"eric"}},
		{"two agents", []string{"claude-opus", "claude-sonnet"}},
		{"the same agent", []string{"eric", "claude-sonnet"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), setAgent("claude-sonnet"),
				route.State{Task: openTask(nil, c.assignees...)}, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []action.Action{{Key: "set-agent:task/5:claude-sonnet:" + cmdKey,
				Kind: action.SetAgent, Target: "task/5", Value: "claude-sonnet"}}
			if !slices.Equal(fd.Actions, want) {
				t.Errorf("actions %+v, want %+v", fd.Actions, want)
			}
			if d.StatusChange != nil || len(d.Requeue) != 0 {
				t.Errorf("status change %+v, requeue %+v, want none", d.StatusChange, d.Requeue)
			}
		})
	}
}

// withAccount is an open task of agent whose row chose account.
func withAccount(agent, account string) *event.Task {
	t := openTask(nil, agent)
	t.Account = account
	return t
}

// TestCommandSetAgentAccount: a task's account choice keeps the agent
// it may move to: one whose runner lists it, or whose runner lists no
// accounts (it ignores the choice), and any agent without a choice.
func TestCommandSetAgentAccount(t *testing.T) {
	for _, c := range []struct{ name, agent, account string }{
		{"runner lists the account", "claude-sonnet", "secondary"},
		{"runner without accounts", "gpt-sol", "secondary"},
		{"no account choice", "claude-sonnet", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, fd := decideCmd(t, accountsRouter(), setAgent(c.agent),
				route.State{Task: withAccount("claude-opus", c.account)}, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []action.Action{{Key: "set-agent:task/5:" + c.agent + ":" + cmdKey,
				Kind: action.SetAgent, Target: "task/5", Value: c.agent}}
			if !slices.Equal(fd.Actions, want) {
				t.Errorf("actions %+v, want %+v", fd.Actions, want)
			}
		})
	}
}

// withEffort is an open task of agent whose row chose effort.
func withEffort(agent, effort string) *event.Task {
	t := openTask(nil, agent)
	t.Effort = effort
	return t
}

// TestCommandSetAgentEffort: a task's row effort keeps the agent it may
// move to: one whose runner takes it, and any agent without a row
// effort (the variant's applies).
func TestCommandSetAgentEffort(t *testing.T) {
	for _, c := range []struct{ name, agent, effort string }{
		{"runner takes the effort", "gpt-sol", "xhigh"},
		{"no row effort", "deepseek", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, fd := decideCmd(t, router(), setAgent(c.agent),
				route.State{Task: withEffort("claude-opus", c.effort)}, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []action.Action{{Key: "set-agent:task/5:" + c.agent + ":" + cmdKey,
				Kind: action.SetAgent, Target: "task/5", Value: c.agent}}
			if !slices.Equal(fd.Actions, want) {
				t.Errorf("actions %+v, want %+v", fd.Actions, want)
			}
		})
	}
}

// TestCommandSetAgentRefusals: a set-agent writes nothing on a done
// task, a no-agent one, or one whose agent run is live; an unknown
// agent is rejected, and so is one whose runner lists accounts but not
// the task's choice or does not take the row's effort.
func TestCommandSetAgentRefusals(t *testing.T) {
	live := replay.Ledger{Runs: []route.RunRecord{liveRun}}
	for _, c := range []struct {
		name    string
		r       route.Router
		agent   string
		task    *event.Task
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"unknown agent", router(), "eric", openTask(nil, "claude-opus"), replay.Ledger{}, route.Reject,
			route.ReasonUnknownAgent},
		{"done", router(), "claude-sonnet", &event.Task{ID: 5, ProjectID: 136, Done: true, Assignees: []string{"claude-opus"}},
			replay.Ledger{}, route.Ignore, route.ReasonTaskDone},
		{"no-agent label", router(), "claude-sonnet", openTask([]string{"no-agent"}), replay.Ledger{}, route.Ignore,
			route.ReasonNoAgentLabel},
		{"live run", router(), "claude-sonnet", openTask(nil, "claude-opus"), live, route.Ignore,
			route.ReasonRunActive},
		{"account the runner does not list", accountsRouter(), "claude-sonnet",
			withAccount("gpt-sol", "tertiary"), replay.Ledger{}, route.Reject, route.ReasonUnknownAccount},
		{"effort the runner does not take", router(), "gpt-sol",
			withEffort("claude-opus", "max"), replay.Ledger{}, route.Reject, route.ReasonUnknownEffort},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, c.r, setAgent(c.agent), route.State{Task: c.task}, c.led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("decision %+v writes", d)
			}
		})
	}
}
