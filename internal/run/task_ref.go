package run

import (
	"regexp"
	"strconv"
)

// BranchPrefix starts the agent branch of a task whose runs are keyed by
// its Gordon id (kelos/task-<id>); LegacyBranchPrefix the one of a task
// whose runs are keyed by its Vikunja id (kelos/vikunja-<id>,
// vikunjaSpawners.branchPrefix), which its runs and pull requests already
// open keep.
const (
	BranchPrefix       = "kelos/task-"
	LegacyBranchPrefix = "kelos/vikunja-"
)

// taskNamePrefix leads the name of every new run of a task, by its
// Gordon id (grdn-<id>-...). The older leads stay in the names of runs
// that already exist: gordonNamePrefix by its Gordon id (task-<id>-...),
// legacyNamePrefix by its Vikunja id (vik-<id>-..., "vikunja" shortened
// to save space).
const (
	taskNamePrefix   = "grdn"
	gordonNamePrefix = "task"
	legacyNamePrefix = "vik"
)

// TaskKey is how a task's new runs are keyed (route.Ledger.RunTask): by
// its Gordon id, which leads their names; VikunjaBranch keeps their agent
// branch kelos/vikunja-<Vikunja id> for a task whose runs pushed it
// before, so an open pull request keeps receiving them. The zero key is a
// task Gordon has no row of.
type TaskKey struct {
	GordonID      int64 `json:"gordon_id"`
	VikunjaBranch bool  `json:"vikunja_branch,omitempty"`
}

// TaskRef is the task an agent branch or a task-led run name names: by
// its Gordon id (Gordon), or by its Vikunja id.
type TaskRef struct {
	ID     int64 `json:"id"`
	Gordon bool  `json:"gordon,omitempty"`
}

// GordonRef and VikunjaRef name a task by its Gordon or its Vikunja id.
func GordonRef(id int64) TaskRef  { return TaskRef{ID: id, Gordon: true} }
func VikunjaRef(id int64) TaskRef { return TaskRef{ID: id} }

// Branch is the task's agent branch.
func (r TaskRef) Branch() string {
	if r.Gordon {
		return BranchPrefix + strconv.FormatInt(r.ID, 10)
	}
	return LegacyBranchPrefix + strconv.FormatInt(r.ID, 10)
}

// formerLead started the name of a run of the task before every run was
// led by its Gordon id (gordonLead): task-<id> or vik-<id>.
func (r TaskRef) formerLead() string {
	if r.Gordon {
		return gordonNamePrefix + "-" + strconv.FormatInt(r.ID, 10)
	}
	return legacyNamePrefix + "-" + strconv.FormatInt(r.ID, 10)
}

// gordonLead starts the name of a run of the task of Gordon id id:
// grdn-<id>.
func gordonLead(id int64) string {
	return taskNamePrefix + "-" + strconv.FormatInt(id, 10)
}

// Matches reports whether the ref names the task of this Vikunja and
// Gordon id (0 for an unknown one, which matches no ref).
func (r TaskRef) Matches(vikunjaID, gordonID int64) bool {
	if r.Gordon {
		return gordonID > 0 && r.ID == gordonID
	}
	return vikunjaID > 0 && r.ID == vikunjaID
}

var (
	taskBranch   = regexp.MustCompile(`^` + regexp.QuoteMeta(BranchPrefix) + `([1-9][0-9]*)$`)
	legacyBranch = regexp.MustCompile(`^` + regexp.QuoteMeta(LegacyBranchPrefix) + `([0-9]+)$`)
)

// ParseBranch returns the task of an agent branch, kelos/task-<id> (its
// Gordon id, only in the canonical form TaskRef.Branch writes, so no
// zero-padded name aliases another task's branch) or
// kelos/vikunja-<digits> (its Vikunja id, read as
// merge_close.task_id_from_branch always has); false for any other branch
// or a zero id.
func ParseBranch(branch string) (TaskRef, bool) {
	for _, b := range []struct {
		re     *regexp.Regexp
		gordon bool
	}{{taskBranch, true}, {legacyBranch, false}} {
		m := b.re.FindStringSubmatch(branch)
		if m == nil {
			continue
		}
		id, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || id <= 0 {
			return TaskRef{}, false
		}
		return TaskRef{ID: id, Gordon: b.gordon}, true
	}
	return TaskRef{}, false
}

// IsAgentBranch reports whether branch is a task's agent branch, of
// either form.
func IsAgentBranch(branch string) bool {
	_, ok := ParseBranch(branch)
	return ok
}

// TaskLeadPattern matches the lead of a task-led run name, grdn-<id>, or
// task-<id> or vik-<id> for a run that already exists, for the name
// parsers (restart, route, notice).
const TaskLeadPattern = `(?:` + taskNamePrefix + `|` + gordonNamePrefix + `|` + legacyNamePrefix + `)-\d+`
