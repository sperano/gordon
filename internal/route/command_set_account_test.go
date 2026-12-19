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

// accountsRouter is the test router whose claude-code runner lists the
// primary and secondary accounts; codex lists none.
func accountsRouter() route.Router {
	r := router()
	runner := r.Config.Runners["claude-code"]
	runner.Accounts = map[string]string{"primary": "claude-oauth-primary", "secondary": "claude-oauth-secondary"}
	runner.DefaultAccount = "primary"
	r.Config.Runners["claude-code"] = runner
	return r
}

// codexAccountsRouter is accountsRouter whose codex runner lists its own
// account, codex-only, and not primary.
func codexAccountsRouter() route.Router {
	r := accountsRouter()
	runner := r.Config.Runners["codex"]
	runner.Accounts = map[string]string{"codex-only": "codex-oauth-only"}
	r.Config.Runners["codex"] = runner
	return r
}

// setAccount is the owner's set-account command naming account.
func setAccount(account string) event.Command {
	return event.Command{Name: event.CommandSetAccount, Account: &account}
}

// accountAction is the set-account action of task 5 for account, keyed
// by the command key key.
func accountAction(key, account string) []action.Action {
	k := "set-account:task/5"
	if account != "" {
		k += ":" + account
	}
	return []action.Action{{Key: k + ":" + key, Kind: action.SetAccount, Target: "task/5", Value: account}}
}

// TestCommandSetAccount: the owner's command sets the task row's account
// through one set-account action per command, an account the runner of
// the task's agent lists or none (""), on an open task, a live run's
// included; without an agent, the project's default agent's runner, else
// the default variant's, decides, and with several agents the project's
// default agent's, as a start naming none, with every assignee's runner
// that lists accounts listing it too (a runner without accounts ignores
// the choice). It changes no status.
func TestCommandSetAccount(t *testing.T) {
	live := replay.Ledger{Runs: []route.RunRecord{liveRun}}
	codexDefault := accountsRouter()
	codexDefault.Config.DefaultVariant = "gpt-sol"
	for _, c := range []struct {
		name    string
		r       route.Router
		account string
		st      route.State
		led     replay.Ledger
	}{
		{"agent's runner lists it", accountsRouter(), "secondary", route.State{Task: openTask(nil, "claude-opus")}, replay.Ledger{}},
		{"none", accountsRouter(), "", route.State{Task: openTask(nil, "gpt-sol")}, replay.Ledger{}},
		{"live run", accountsRouter(), "primary", route.State{Task: openTask(nil, "claude-opus")}, live},
		{"no agent: the project's default agent", codexDefault, "primary",
			route.State{Task: openTask(nil), DefaultAgent: "claude-sonnet"}, replay.Ledger{}},
		{"no agent nor default: the default variant", accountsRouter(), "primary", route.State{Task: openTask(nil)},
			replay.Ledger{}},
		{"several agents: the project's default agent, as a start", accountsRouter(), "primary",
			route.State{Task: openTask(nil, "gpt-sol", "claude-opus"), DefaultAgent: "claude-sonnet"}, replay.Ledger{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, c.r, setAccount(c.account), c.st, c.led)
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			if want := accountAction(cmdKey, c.account); !slices.Equal(fd.Actions, want) {
				t.Errorf("actions %+v, want %+v", fd.Actions, want)
			}
			if d.StatusChange != nil || len(d.Requeue) != 0 {
				t.Errorf("status change %+v, requeue %+v, want none", d.StatusChange, d.Requeue)
			}
		})
	}
}

// TestCommandSetAccountRefusals: an account the runner of the task's agent
// does not list is rejected (a runner without accounts lists none; the
// fallback agent's runner decides without one agent, and with several
// every assignee's runner that lists accounts must list it), a done task refused
// and an archived one too; none writes.
func TestCommandSetAccountRefusals(t *testing.T) {
	done := &event.Task{ID: 5, GordonID: 5, ProjectID: 136, Done: true, Assignees: []string{"claude-opus"}}
	codexDefault := accountsRouter()
	codexDefault.Config.DefaultVariant = "gpt-sol"
	for _, c := range []struct {
		name    string
		r       route.Router
		account string
		st      route.State
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"unlisted account", accountsRouter(), "tertiary", route.State{Task: openTask(nil, "claude-opus")}, replay.Ledger{},
			route.Reject, route.ReasonUnknownAccount},
		{"runner without accounts", accountsRouter(), "primary", route.State{Task: openTask(nil, "gpt-sol")}, replay.Ledger{},
			route.Reject, route.ReasonUnknownAccount},
		{"no accounts configured", router(), "primary", route.State{Task: openTask(nil, "claude-opus")}, replay.Ledger{},
			route.Reject, route.ReasonUnknownAccount},
		{"no agent: the project's default agent's runner", accountsRouter(), "primary",
			route.State{Task: openTask(nil), DefaultAgent: "gpt-sol"}, replay.Ledger{}, route.Reject, route.ReasonUnknownAccount},
		{"no agent nor default: the default variant's runner", codexDefault, "primary", route.State{Task: openTask(nil)},
			replay.Ledger{}, route.Reject, route.ReasonUnknownAccount},
		{"several agents: the project's default agent's runner", accountsRouter(), "primary",
			route.State{Task: openTask(nil, "claude-opus", "claude-sonnet"), DefaultAgent: "gpt-sol"}, replay.Ledger{},
			route.Reject, route.ReasonUnknownAccount},
		{"several agents: an assignee's runner lists other accounts", codexAccountsRouter(), "primary",
			route.State{Task: openTask(nil, "gpt-sol", "claude-opus"), DefaultAgent: "claude-sonnet"}, replay.Ledger{},
			route.Reject, route.ReasonUnknownAccount},
		{"done", accountsRouter(), "primary", route.State{Task: done}, replay.Ledger{}, route.Ignore, route.ReasonTaskDone},
		{"archived", accountsRouter(), "primary", route.State{Task: openTask(nil, "claude-opus")}, archived("backlog"),
			route.Ignore, route.ReasonTaskArchived},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, c.r, setAccount(c.account), c.st, c.led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("decision %+v writes", d)
			}
		})
	}
}

// TestCommandSetAccountReads: a set-account reads its fresh task and its
// project's default agent, whose runner decides without an agent.
func TestCommandSetAccountReads(t *testing.T) {
	ev, err := event.Parse(cmd(t, setAccount("primary")))
	if err != nil {
		t.Fatal(err)
	}
	want := route.Reads{Task: 5, OwnerRequest: true, ProjectDefaults: true}
	if got := router().Reads(ev); got != want {
		t.Errorf("reads %+v, want %+v", got, want)
	}
}

// TestNewTaskAccount: a create-task's account its agent's runner lists is
// the task's; one it does not list, or any for a runner without accounts,
// is refused.
func TestNewTaskAccount(t *testing.T) {
	r := accountsRouter()
	sillage, _ := r.Config.ProjectNamed("sillage")
	cases := []struct {
		name, agent, account, reason string
	}{
		{"listed", "claude-opus", "secondary", ""},
		{"none", "gpt-sol", "", ""},
		{"unlisted", "claude-opus", "tertiary", route.ReasonUnknownAccount},
		{"runner without accounts", "gpt-sol", "primary", route.ReasonUnknownAccount},
	}
	for _, c := range cases {
		spec, reason := r.NewTask(sillage, route.ProjectDefaults{}, event.CommandNewTask{Title: "T", Agent: c.agent, Account: c.account})
		if reason != c.reason || spec.Account != c.account {
			t.Errorf("%s: account %q reason %q, want %q %q", c.name, spec.Account, reason, c.account, c.reason)
		}
	}
}
