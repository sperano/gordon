package route

import (
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

// ReasonAgentSet is a set-agent naming the task's one agent already.
const ReasonAgentSet = "agent-set"

// cmdSetAgent makes c.Agent the task's one agent, the variant its next
// runs take (a start, a follow-up, a conflict run): a set-agent action
// whose key ends with the command's, so every command is its own write
// and a redelivered one writes once. It is refused on a done task, on
// one no agent may take (the no-agent label) and while an agent run of
// the task is live, which keeps the agent it started with; a name that
// is no agent is rejected.
func (r Router) cmdSetAgent(fd *FamilyDecision, c event.Command, t event.Task, led Ledger) {
	p := r.Config.Policy
	switch agents := r.agents(t); {
	case !r.Config.IsAgent(c.Agent):
		fd.Outcome, fd.Reason = Reject, ReasonUnknownAgent
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case p.NoAgentLabel != "" && t.HasLabel(p.NoAgentLabel):
		refuse(fd, ReasonNoAgentLabel)
	case len(liveRuns(t, led)) > 0:
		refuse(fd, ReasonRunActive)
	case len(agents) == 1 && agents[0] == c.Agent:
		fd.Outcome, fd.Reason = Duplicate, ReasonAgentSet
	default:
		a := action.New(action.SetAgent, action.VikunjaTask(t.ID), c.Agent)
		a.Key += ":" + c.Key
		fd.Outcome, fd.Actions = Act, []action.Action{a}
	}
}
