package event

import (
	"fmt"
	"slices"
)

// OriginClusterTriage is the origin of a task the cluster triage agent
// filed through Gordon's MCP server: the task carries the cluster-triage
// label, the mark the triage's tasks filed through Vikunja carry too
// (the task sync does not read it).
const OriginClusterTriage = "cluster-triage"

// NewTaskOrigins are the origins a create-task may give its task.
var NewTaskOrigins = []string{OriginClusterTriage}

// AgentProjectCommands are the commands on a project only an agent
// without a task of its own sends, through Gordon's MCP server (the
// cluster triage identity): a create-task with an origin.
var AgentProjectCommands = []CommandName{CommandCreateTask}

// validOrigin checks a new task's origin's shape.
func (n CommandNewTask) validOrigin() error {
	if n.Origin != "" && !slices.Contains(NewTaskOrigins, n.Origin) {
		return fmt.Errorf("%w: origin %q: a new task takes one of %v", ErrMalformed, n.Origin, NewTaskOrigins)
	}
	return nil
}

// checkCreateTaskOrigin refuses a create-task its row may not send: an
// origin on any row but an agent's, and on an agent's row a create-task
// without an origin or with what only the owner gives a task (a first
// message, a branch, uploads, auto-merge).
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
	case n.Origin == "":
		return fmt.Errorf("%w: an agent's create-task takes an origin", ErrMalformed)
	case n.Send || n.BranchedFrom != 0 || len(n.Attachments) > 0:
		return fmt.Errorf("%w: an agent's create-task neither sends, branches nor attaches", ErrMalformed)
	case n.AutoMerge:
		return fmt.Errorf("%w: an agent's create-task does not set auto-merge", ErrMalformed)
	}
	return nil
}
