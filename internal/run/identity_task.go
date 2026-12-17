package run

import (
	"fmt"
	"slices"
	"strconv"
)

// prFamilies are the families of runs on a pull request, which push its
// head, not their task's branch.
var prFamilies = []Family{PRFollowUp, PRReview, PRConflict}

// lead starts the name of a task-led run, grdn-<GordonTaskID>; false for
// a run with no Gordon id (a pull request whose head is no agent
// branch).
func (i Identity) lead() (string, bool) {
	if i.GordonTaskID <= 0 {
		return "", false
	}
	return gordonLead(i.GordonTaskID), true
}

// Task is the task the identity's GordonTaskID names.
func (i Identity) Task() TaskRef { return GordonRef(i.GordonTaskID) }

// TaskBranch is the agent branch of the identity's task, whether or not
// the run clones it (an answer reads it): kelos/task-<GordonTaskID>; for
// a task run stored before every run had a Gordon id (a limit restart
// rebuilds it), the branch its task pushed then, kelos/vikunja-<TaskID>;
// "" for a run without a task, or on a pull request (its branch is its
// head, whatever task it names).
func (i Identity) TaskBranch() string {
	switch {
	case slices.Contains(prFamilies, i.Family):
		return ""
	case i.GordonTaskID > 0:
		return i.Task().Branch()
	case i.TaskID > 0:
		return storedBranchPrefix + strconv.FormatInt(i.TaskID, 10)
	default:
		return ""
	}
}

// prRunName names a pull-request run <lead>-<workspace>-<kind>-<detail>
// when it has a task's lead (lead, taskLedName), else
// notask-<workspace>-<kind>-<detail>. An empty kind (a review run, which
// carries no action word) drops its separator.
func (i Identity) prRunName(kind, detail, suffix string) string {
	mid := detail
	if kind != "" {
		mid = kind + "-" + detail
	}
	if lead, ok := i.lead(); ok {
		return taskLedName(lead, i.Workspace, mid, suffix)
	}
	return fmt.Sprintf("%s-%s-%s", noTaskNamePrefix, i.Workspace, mid)
}

// taskLedName is <lead>-<workspace>-<rest>, or
// <lead>-<WorkspaceCode>-<rest> when that name and suffix would not fit
// MaxNameLength: a run with a task keeps its lead however long its
// workspace. A name still too long is the router's to refuse.
func taskLedName(lead, workspace, rest, suffix string) string {
	name := fmt.Sprintf("%s-%s-%s", lead, workspace, rest)
	if len(name)+len(suffix) <= MaxNameLength {
		return name
	}
	return fmt.Sprintf("%s-%s-%s", lead, WorkspaceCode(workspace), rest)
}
