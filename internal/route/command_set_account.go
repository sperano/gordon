package route

import (
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

// ReasonUnknownAccount rejects a set-account, or a create-task, naming an
// account the task's agent's runner does not list.
const ReasonUnknownAccount = "unknown-account"

// ReasonAccountDisabled rejects a set-account, or a create-task, naming
// an account the runner lists but the global settings do not offer
// (route.AccountSettings).
const ReasonAccountDisabled = "account-disabled"

// cmdSetAccount sets the task row's subscription account choice, which
// its next runs take before their runner's default account ("" takes the
// default): a set-account action whose key ends with the command's, so
// every command is its own write and a redelivered one writes once. An
// account the task's runs could not take is rejected
// (accountRunnable), and so is one the global settings do not offer
// (State.OffAccounts), except the runner's default account, which is
// accepted even when off (accountOff); a done task is refused (an
// archived one before, runCommand). A live run keeps the account it started with: the change
// applies from the next run, so it is not refused. A command naming the
// row's current choice still acts: an earlier set-account may still be
// queued, and the owner's last command wins.
func (r Router) cmdSetAccount(fd *FamilyDecision, c event.Command, t event.Task, st State) {
	account := *c.Account
	switch {
	case account != "" && !r.accountRunnable(t, st, account):
		fd.Outcome, fd.Reason = Reject, ReasonUnknownAccount
	case account != "" && r.accountOff(r.taskAgent(t, st), account, st.OffAccounts):
		fd.Outcome, fd.Reason = Reject, ReasonAccountDisabled
	case t.Done:
		refuse(fd, ReasonTaskDone)
	default:
		a := action.New(action.SetAccount, action.Task(t.ID), account)
		a.Key += ":" + c.Key
		fd.Outcome, fd.Actions = Act, []action.Action{a}
	}
}

// accountOff reports whether a task of agent may not choose account
// because the global settings do not offer it (off): never for the
// default account of agent's runner, which the account choices offer
// and its runs take all the same (dispatch's offeredChoice), even when
// the settings name it off.
func (r Router) accountOff(agent, account string, off []string) bool {
	runner, _ := r.Config.RunnerOf(agent)
	return account != runner.DefaultAccount && slices.Contains(off, account)
}

// accountRunnable reports whether the task's runs can take account: the
// runner of taskAgent lists it, and, with several agents, so does every
// assignee's runner that lists accounts (runsAccount), since a start may
// name any of them. A start naming an agent that is no assignee is
// checked at dispatch alone (task-spec-unknown-account).
func (r Router) accountRunnable(t event.Task, st State, account string) bool {
	if !r.accountListed(r.taskAgent(t, st), account) {
		return false
	}
	for _, agent := range r.agents(t) {
		if !r.runsAccount(agent, account) {
			return false
		}
	}
	return true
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
