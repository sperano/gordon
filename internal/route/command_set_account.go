package route

import (
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

// ReasonUnknownAccount rejects a set-account, or a create-task, naming an
// account the task's agent's runner does not list.
const ReasonUnknownAccount = "unknown-account"

// cmdSetAccount sets the task row's subscription account choice, which
// its next runs take before their runner's default account ("" takes the
// default): a set-account action whose key ends with the command's, so
// every command is its own write and a redelivered one writes once. An
// account the runner of the task's agent does not list is rejected
// (accountListed); a done task is refused (an archived one before,
// runCommand). A live run keeps the account it started with: the change
// applies from the next run, so it is not refused. A command naming the
// row's current choice still acts: an earlier set-account may still be
// queued, and the owner's last command wins.
func (r Router) cmdSetAccount(fd *FamilyDecision, c event.Command, t event.Task, st State) {
	account := *c.Account
	switch {
	case account != "" && !r.accountListed(r.taskAgents(t, st), account):
		fd.Outcome, fd.Reason = Reject, ReasonUnknownAccount
	case t.Done:
		refuse(fd, ReasonTaskDone)
	default:
		a := action.New(action.SetAccount, action.Task(t.ID), account)
		a.Key += ":" + c.Key
		fd.Outcome, fd.Actions = Act, []action.Action{a}
	}
}

// taskAgents are the agents whose runs a task's account applies to: its
// agents, else its project's default agent (State.DefaultAgent), else the
// configuration's default_variant.
func (r Router) taskAgents(t event.Task, st State) []string {
	if agents := r.agents(t); len(agents) > 0 {
		return agents
	}
	if st.DefaultAgent != "" {
		return []string{st.DefaultAgent}
	}
	return []string{r.Config.DefaultVariant}
}

// accountListed reports whether the runner of every one of agents lists
// account: false for an agent the configuration does not know, and for
// no agents.
func (r Router) accountListed(agents []string, account string) bool {
	for _, agent := range agents {
		runner, ok := r.Config.RunnerOf(agent)
		if !ok || !slices.Contains(runner.AccountNames(), account) {
			return false
		}
	}
	return len(agents) > 0
}
