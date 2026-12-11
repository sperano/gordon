package run

import (
	"fmt"
	"slices"
)

// prFamilies are the families of runs on a pull request, which push its
// head, not their task's branch.
var prFamilies = []Family{PRFollowUp, PRReview, PRConflict}

// lead starts the name of a task-led run; false for a run with no task
// (a pull request's head no agent branch, or naming a task Gordon has no
// row of). A GordonLead identity leads with grdn-<GordonTaskID>; one
// stored before that lead with the one its name had: task-<GordonTaskID>,
// vik-<TaskID>, or its pull request's head branch's (TaskRef.formerLead).
// A task run with GordonLead but no Gordon id (only a ledger without the
// task's row answers so) keeps vik-<TaskID>.
func (i Identity) lead() (string, bool) {
	switch {
	case i.GordonLead && i.GordonTaskID > 0:
		return gordonLead(i.GordonTaskID), true
	case i.TaskID > 0:
		return i.Task().formerLead(), true
	case i.GordonLead:
		return "", false
	}
	ref, ok := ParseBranch(i.HeadRef)
	return ref.formerLead(), ok
}

// Keyed is the identity named and branched as key says (TaskKey): led
// by its task's Gordon id, its branch kept kelos/vikunja-<TaskID> when
// key says so. A pull-request run's key is its head's task's; its branch
// stays its head.
func (i Identity) Keyed(key TaskKey) Identity {
	i.GordonTaskID, i.VikunjaBranch, i.GordonLead = key.GordonID, key.VikunjaBranch, true
	return i
}

// FormerNames are the names a GordonLead identity's run had before every
// run was led by its task's Gordon id: led by task-<GordonTaskID> and by
// vik-<TaskID> for a task run, by its head branch's former lead for a
// pull-request run. A run already started under one of them is the same
// run (the router's duplicate check). None for any other identity; never
// Name itself.
func (i Identity) FormerNames() []string {
	if !i.GordonLead {
		return nil
	}
	name := i.Name()
	var names []string
	add := func(id Identity) {
		if n := id.Name(); n != "" && n != name && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	former := i
	former.GordonLead = false
	add(former)
	if i.TaskID > 0 && i.GordonTaskID > 0 {
		former.GordonTaskID = 0
		add(former)
	}
	return names
}

// Task is the task the identity's TaskID names: by its Gordon id when
// GordonTaskID is set, else by its Vikunja id.
func (i Identity) Task() TaskRef {
	if i.GordonTaskID > 0 {
		return GordonRef(i.GordonTaskID)
	}
	return VikunjaRef(i.TaskID)
}

// TaskBranch is the agent branch of the identity's task, whether or not
// the run clones it (an answer reads it): kelos/task-<GordonTaskID>, or
// kelos/vikunja-<TaskID> without a Gordon id or with VikunjaBranch; ""
// for a run without a task, or on a pull request (its branch is its
// head, whatever task it names).
func (i Identity) TaskBranch() string {
	switch {
	case i.TaskID <= 0 && i.GordonTaskID <= 0, slices.Contains(prFamilies, i.Family):
		return ""
	case i.GordonTaskID > 0 && !i.VikunjaBranch:
		return GordonRef(i.GordonTaskID).Branch()
	default:
		return VikunjaRef(i.TaskID).Branch()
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
