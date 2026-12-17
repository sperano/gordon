package run

import (
	"regexp"
	"strconv"
)

// BranchPrefix starts a task's agent branch, kelos/task-<Gordon id>.
const BranchPrefix = "kelos/task-"

// storedBranchPrefix starts the agent branch a task pushed, by its ledger
// key, before every run had a Gordon id: only a task run's identity
// stored then without one keeps it (Identity.TaskBranch). No parser reads
// it.
const storedBranchPrefix = "kelos/vikunja-"

// taskNamePrefix leads the name of every run of a task, by its Gordon id
// (grdn-<id>-...).
const taskNamePrefix = "grdn"

// TaskRef is the task an agent branch names, by its Gordon id.
type TaskRef struct {
	ID int64 `json:"id"`
}

// GordonRef names the task of Gordon id id.
func GordonRef(id int64) TaskRef { return TaskRef{ID: id} }

// Branch is the task's agent branch.
func (r TaskRef) Branch() string {
	return BranchPrefix + strconv.FormatInt(r.ID, 10)
}

// gordonLead starts the name of a run of the task of Gordon id id:
// grdn-<id>.
func gordonLead(id int64) string {
	return taskNamePrefix + "-" + strconv.FormatInt(id, 10)
}

// Matches reports whether the ref names the task of this Gordon id (0
// for an unknown one, which matches no ref).
func (r TaskRef) Matches(gordonID int64) bool {
	return gordonID > 0 && r.ID == gordonID
}

var taskBranch = regexp.MustCompile(`^` + regexp.QuoteMeta(BranchPrefix) + `([1-9][0-9]*)$`)

// ParseBranch returns the task of an agent branch, kelos/task-<id>, its
// Gordon id, only in the canonical form TaskRef.Branch writes (so no
// zero-padded name aliases another task's branch); false for any other
// branch, kelos/vikunja-<id> included.
func ParseBranch(branch string) (TaskRef, bool) {
	m := taskBranch.FindStringSubmatch(branch)
	if m == nil {
		return TaskRef{}, false
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return TaskRef{}, false
	}
	return TaskRef{ID: id}, true
}

// IsAgentBranch reports whether branch is a task's agent branch.
func IsAgentBranch(branch string) bool {
	_, ok := ParseBranch(branch)
	return ok
}

// TaskLeadPattern matches the lead of a task-led run name, grdn-<id>, for
// the name parsers (restart, route, notice).
const TaskLeadPattern = taskNamePrefix + `-\d+`
