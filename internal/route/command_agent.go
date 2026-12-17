package route

import (
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
)

// Labels of the task flags a set-flag command sets (the task sync reads
// them back into the task row).
const (
	LocalLabel       = "local"
	ManualStepsLabel = "manual steps after merge"
)

// ClusterTriageLabel is the label of a task of origin
// event.OriginClusterTriage, the one the triage's tasks filed through
// Vikunja carry; the task sync does not read it.
const ClusterTriageLabel = "cluster-triage"

// originLabels are the label of each create-task origin.
var originLabels = map[string]string{event.OriginClusterTriage: ClusterTriageLabel}

// flagLabels are the label of each flag.
var flagLabels = map[event.FlagName]string{event.FlagLocal: LocalLabel, event.FlagManualSteps: ManualStepsLabel}

// ReasonFlagSet is a set-flag whose flag already has the value asked.
const ReasonFlagSet = "flag-set"

// SubtaskSpec is a create-subtask action's detail: the subtask's title
// and its description, already rendered to HTML.
type SubtaskSpec struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// runAgentCommand decides a comment or set-flag of the agent of the
// fresh task t; it reports false for any other command (a
// create-subtask is a one-subtask create-subtasks: runSubtaskCommand).
func (r Router) runAgentCommand(fd *FamilyDecision, c event.Command, t event.Task) bool {
	switch c.Name {
	case event.CommandComment:
		r.cmdComment(fd, c, t)
	case event.CommandSetFlag:
		cmdSetFlag(fd, *c.Flag, t)
	default:
		return false
	}
	return true
}

// cmdComment records the agent's reply on its task's thread, named for
// the command's author (a workstation agent or the global chat), else the task's agent: a
// post-notice whose key names the command and whose detail is the agent
// and the text (notice.AgentReplyDetail).
func (r Router) cmdComment(fd *FamilyDecision, c event.Command, t event.Task) {
	agent := c.Author
	if agent == "" {
		agent = notice.UnnamedAgent
		if agents := r.agents(t); len(agents) == 1 {
			agent = agents[0]
		}
	}
	a := action.New(action.PostNotice, action.VikunjaTask(t.ID), notice.AgentReply)
	a.Key += ":" + c.Key
	a.Detail = notice.NewAgentReply(agent, c.Text).String()
	fd.Outcome, fd.Actions = Act, []action.Action{a}
}

// cmdSetFlag adds or removes the flag's label, unless the fresh task
// already carries it as asked.
func cmdSetFlag(fd *FamilyDecision, f event.CommandFlag, t event.Task) {
	label := flagLabels[f.Name]
	if t.HasLabel(label) == f.Set {
		fd.Outcome, fd.Reason = Duplicate, ReasonFlagSet
		return
	}
	kind := action.AddLabel
	if !f.Set {
		kind = action.RemoveLabel
	}
	fd.Outcome, fd.Actions = Act, []action.Action{action.New(kind, action.VikunjaTask(t.ID), label)}
}
