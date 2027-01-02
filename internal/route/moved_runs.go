package route

import (
	"slices"

	"github.com/sperano/gordon/internal/run"
)

// MovedRun reports a run of the task's work that no longer counts as
// its work: finished, and recorded in a project other than project, the
// task's current one. Such a run is what an agent leaves when it moves
// its misfiled task to another project: its Workspace was the old
// project's, and it opened no pull request (a move is refused while one
// is open). A live run counts whatever its project, and so does a run
// recorded with no project.
func MovedRun(rec RunRecord, project string) bool {
	return !rec.Active && rec.Project != "" && rec.Project != project
}

// workRuns are the runs of t's work (run.TaskFamilies) that count as
// its work in project, its current project: every one but a moved run
// (MovedRun).
func workRuns(t int64, project string, led Ledger) []RunRecord {
	return slices.DeleteFunc(led.TaskRuns(t, run.TaskFamilies), func(rec RunRecord) bool {
		return MovedRun(rec, project)
	})
}

// onlyMovedRuns reports a task whose work runs are all moved runs, and
// at least one: the task an agent moved out of its old project reads as
// a draft in project, its current one.
func onlyMovedRuns(t int64, project string, led Ledger) bool {
	recs := led.TaskRuns(t, run.TaskFamilies)
	return len(recs) > 0 && !slices.ContainsFunc(recs, func(rec RunRecord) bool { return !MovedRun(rec, project) })
}
