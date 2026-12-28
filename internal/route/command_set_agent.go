package route

import (
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

// cmdSetAgent makes c.Agent the task's one agent, the variant its next
// runs take (a start, a follow-up, a conflict run): a set-agent action
// whose key ends with the command's, so every command is its own write
// and a redelivered one writes once. It is refused on a done task, on
// one no agent may take (the no-agent label) and while an agent run of
// the task is live, which keeps the agent it started with; a name that
// is no agent is rejected, and so is one whose runner lists accounts
// but not the task's account choice (ReasonUnknownAccount): its runs
// would be refused at dispatch until the owner reset the choice, so
// set-account comes first. A runner without accounts ignores the
// choice and is taken. Likewise a row effort the new agent's runner
// does not take (ReasonUnknownEffort) is rejected, since every run of
// the task would be refused unsupported-effort; with no row effort the
// variant's applies and any agent is taken. A command naming the task's current agent
// acts too: an earlier set-agent may still be queued, and the action's
// applied check, not the assignees read here, makes it a no-op, so the
// owner's last choice wins.
func (r Router) cmdSetAgent(fd *FamilyDecision, c event.Command, t event.Task, led Ledger) {
	p := r.Config.Policy
	switch {
	case !r.Config.IsAgent(c.Agent):
		fd.Outcome, fd.Reason = Reject, ReasonUnknownAgent
	case !r.runsAccount(c.Agent, t.Account):
		fd.Outcome, fd.Reason = Reject, ReasonUnknownAccount
	case !r.runsEffort(c.Agent, t.Effort):
		fd.Outcome, fd.Reason = Reject, ReasonUnknownEffort
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case p.NoAgentLabel != "" && t.HasLabel(p.NoAgentLabel):
		refuse(fd, ReasonNoAgentLabel)
	case len(liveRuns(t, led)) > 0:
		refuse(fd, ReasonRunActive)
	default:
		a := action.New(action.SetAgent, action.Task(t.ID), c.Agent)
		a.Key += ":" + c.Key
		fd.Outcome, fd.Actions = Act, []action.Action{a}
	}
}

// runsAccount reports whether a run of agent can take the task account
// choice account: no choice, a runner without accounts (it ignores the
// choice), or one that lists it.
func (r Router) runsAccount(agent, account string) bool {
	runner, ok := r.Config.RunnerOf(agent)
	return account == "" || !ok || len(runner.Accounts) == 0 || slices.Contains(runner.AccountNames(), account)
}

// runsEffort reports whether a run of agent can take the task row's
// effort: no row effort (the variant's applies), or one the agent's
// runner lists. An agent without a runner is the dispatch's to refuse.
func (r Router) runsEffort(agent, effort string) bool {
	runner, ok := r.Config.RunnerOf(agent)
	return effort == "" || !ok || slices.Contains(runner.Efforts, effort)
}
