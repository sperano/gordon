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
	case account != "" && !r.accountListed(r.taskAgent(t, st), account):
		fd.Outcome, fd.Reason = Reject, ReasonUnknownAccount
	case t.Done:
		refuse(fd, ReasonTaskDone)
	default:
		a := action.New(action.SetAccount, action.Task(t.ID), account)
		a.Key += ":" + c.Key
		fd.Outcome, fd.Actions = Act, []action.Action{a}
	}
}

// taskAgent is the agent whose runs a task's account applies to, as
// startAgent picks it for a start naming none: the task's one agent,
// else (none, or several) its project's default agent
// (State.DefaultAgent), else the configuration's default_variant.
func (r Router) taskAgent(t event.Task, st State) string {
	if agents := r.agents(t); len(agents) == 1 {
		return agents[0]
	}
	if st.DefaultAgent != "" {
		return st.DefaultAgent
	}
	return r.Config.DefaultVariant
}

// accountListed reports whether the runner of agent lists account:
// false for an agent the configuration does not know.
func (r Router) accountListed(agent, account string) bool {
	runner, ok := r.Config.RunnerOf(agent)
	return ok && slices.Contains(runner.AccountNames(), account)
}
