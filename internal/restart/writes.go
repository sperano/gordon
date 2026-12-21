package restart

import (
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// A restart's annotations (dispatch.RestartsAnnotation,
// dispatch.RestartOfAnnotation).
const (
	RestartsAnnotation  = dispatch.RestartsAnnotation
	RestartOfAnnotation = dispatch.RestartOfAnnotation
)

// inboxAnnotation is the generation marker the restart keeps: the
// submission tells its own Task by it.
const inboxAnnotation = dispatch.InboxAnnotation

// Task is the limit restart's copy of the stopped Task
// (dispatch.RestartTask): the same generation, recorded on the stopped
// run's inbox row.
func Task(t kelos.Task, name string, attempt int) kelos.Task {
	return dispatch.RestartTask(t, name, attempt)
}

// prFamilies are the runs that report on their pull request.
var prFamilies = []run.Family{run.PRFollowUp, run.PRConflict}

// restartWrites are the restart's submission and, once it is submitted,
// its notices on a task: the restart notice and the start notice
// the restarted pod's init container posted in legacy. A pull request
// gets none: a conflict run's conflict-started notice is its first
// submission's only.
func (r *Reaper) restartWrites(f store.FailedRun, rn route.Run) []action.Action {
	submit := action.New(action.SubmitTask, action.KelosTask(route.KelosNamespace, rn.Name), "")
	out := []action.Action{submit}
	id := f.Identity
	if id.TaskID > 0 {
		target := action.Task(id.TaskID)
		out = append(out, action.Notice(target, notice.Restart, rn.Name).WaitFor(submit),
			action.Notice(target, notice.Start, rn.Name).WaitFor(submit))
	}
	return out
}

// gaveUp is the gave-up notice on the stopped run's task and, for
// a run of prFamilies, on its pull request (legacy
// reported a PR run's give-up nowhere); none for a run of neither. A
// review gets the completion of the check it may have left unfinished.
func (r *Reaper) gaveUp(s stopped) []action.Action {
	f := s.run
	var out []action.Action
	if f.Identity.TaskID > 0 {
		out = append(out, action.Notice(action.Task(f.Identity.TaskID), notice.RestartGaveUp, f.Name))
	}
	if target, ok := r.pullRequest(f); ok {
		out = append(out, action.Notice(target, notice.RestartGaveUp, f.Name))
	}
	return append(out, r.unfinishedReview(s)...)
}

// unfinishedReview is, for a stopped review run no restart follows (it
// gave up, or its restart's name is too long), the completion of the
// review check it may have left unfinished: the observer leaves a limit
// stop to this pass (lifecycle.Failures), so nothing else completes it.
// The GitHub writer decides from the check's fresh state; none for any
// other run.
func (r *Reaper) unfinishedReview(s stopped) []action.Action {
	id := s.run.Identity
	repo := r.repository(s.run.Project)
	if id.Family != run.PRReview || repo == "" || id.PR <= 0 || id.Reviewer == "" || id.HeadSHA == "" {
		return nil
	}
	ended := ""
	if s.task.Status != nil {
		ended = s.task.Status.CompletionTime
	}
	return []action.Action{action.UnfinishedReview(repo, id.PR, route.ReviewCheckPrefix+id.Reviewer, id.HeadSHA, s.run.Name, ended)}
}

// pullRequest is the pull request a run of prFamilies reports on.
func (r *Reaper) pullRequest(f store.FailedRun) (action.Target, bool) {
	id := f.Identity
	repo := r.repository(f.Project)
	if repo == "" || id.PR <= 0 || !slices.Contains(prFamilies, id.Family) {
		return "", false
	}
	return action.PullRequest(repo, id.PR), true
}

func (r *Reaper) repository(project string) string {
	for _, p := range r.Config.Projects {
		if p.Name == project {
			return p.Repository
		}
	}
	return ""
}
