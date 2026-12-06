package route

import (
	"encoding/json"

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

// runAgentCommand decides a comment, create-subtask or set-flag of the
// agent of the fresh task t; it reports false for any other command.
func (r Router) runAgentCommand(fd *FamilyDecision, c event.Command, t event.Task) bool {
	switch c.Name {
	case event.CommandComment:
		r.cmdComment(fd, c, t)
	case event.CommandCreateSubtask:
		cmdCreateSubtask(fd, c, t)
	case event.CommandSetFlag:
		cmdSetFlag(fd, *c.Flag, t)
	default:
		return false
	}
	return true
}

// cmdComment posts the agent's reply on its task as Gordon's user, under
// a line naming the task's agent: a post-notice whose key names the
// command and whose detail is the text, recovered as any notice.
func (r Router) cmdComment(fd *FamilyDecision, c event.Command, t event.Task) {
	agent := notice.UnnamedAgent
	if agents := r.agents(t); len(agents) == 1 {
		agent = agents[0]
	}
	a := action.New(action.PostNotice, action.VikunjaTask(t.ID), notice.AgentReply)
	a.Key += ":" + c.Key
	a.Detail = notice.AgentReplyText(agent, c.Text)
	fd.Outcome, fd.Actions = Act, []action.Action{a}
}

// cmdCreateSubtask creates a subtask of the task: a create-subtask
// action whose value is the command's key (the subtask's mark) and whose
// detail is its title and rendered description.
func cmdCreateSubtask(fd *FamilyDecision, c event.Command, t event.Task) {
	spec := SubtaskSpec{Title: c.Subtask.Title, Description: notice.Markdown(c.Subtask.Description)}
	detail, err := json.Marshal(spec)
	if err != nil {
		panic(err) // a plain struct always marshals
	}
	a := action.New(action.CreateSubtask, action.VikunjaTask(t.ID), c.Key)
	a.Detail = string(detail)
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
