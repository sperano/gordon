package event

import (
	"fmt"
	"slices"
)

// OriginClusterTriage is the origin of a task the cluster triage agent
// filed through Gordon's MCP server: the task carries the cluster-triage
// label, the mark the triage's tasks filed through Vikunja once carried too.
const OriginClusterTriage = "cluster-triage"

// NewTaskOrigins are the origins a create-task may give its task.
var NewTaskOrigins = []string{OriginClusterTriage}

// AgentProjectCommands are the commands on a project an agent sends
// through Gordon's MCP server: a create-task, the cluster triage
// identity's (with its origin) or a task agent's standalone task (with
// none, related to the agent's task).
var AgentProjectCommands = []CommandName{CommandCreateTask}

// validOrigin checks a new task's origin's shape.
func (n CommandNewTask) validOrigin() error {
	if n.Origin != "" && !slices.Contains(NewTaskOrigins, n.Origin) {
		return fmt.Errorf("%w: origin %q: a new task takes one of %v", ErrMalformed, n.Origin, NewTaskOrigins)
	}
	return nil
}

// checkCreateTaskOrigin refuses a create-task its row may not send: an
// origin on any row but an agent's, and on an agent's row what only the
// owner gives a task (a first message, a branch, uploads, auto-merge:
// an agent's task takes its project's auto-merge setting).
func checkCreateTaskOrigin(c Command, agent bool) error {
	n := c.NewTask
	if c.Name != CommandCreateTask || n == nil {
		return nil
	}
	switch {
	case n.Origin != "" && !agent:
		return fmt.Errorf("%w: only an agent's create-task takes an origin", ErrMalformed)
	case !agent:
		return nil
	case n.Send || n.AskFirst || n.PlanNow || n.BranchedFrom != 0 || len(n.Attachments) > 0:
		return fmt.Errorf("%w: an agent's create-task neither sends, branches nor attaches", ErrMalformed)
	case n.AutoMerge != nil:
		return fmt.Errorf("%w: an agent's create-task does not set auto-merge", ErrMalformed)
	}
	return nil
}
