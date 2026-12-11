package lifecycle

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// FailureStore is the part of the store the failure hook uses.
type FailureStore interface {
	QueueRunActions(ctx context.Context, inboxID int64, family run.Family, project string, actions []action.Action) error
}

// agentRunFamilies are the families whose runs work on a Vikunja task.
var agentRunFamilies = append(slices.Clone(run.AgentFamilies), followUps...)

// prRunFamilies are the runs that work on a pull request and report
// their failure there.
var prRunFamilies = []run.Family{run.PRFollowUp, run.PRConflict}

// Failures is the observer's hook for Gordon's own runs. On a Vikunja
// task (report_failures.py), a Failed run gets the failed notice and the
// agent-error label; the run's end leaves the task waiting on the owner
// (submit.RunStatus), which its status label shows. A Failed PR follow-up or conflict run gets a
// failure notice on its pull request; a Succeeded follow-up, the
// mark-ready of its pull request. A review run that ended either way gets
// the completion of the review check it may have left unfinished, which
// the GitHub writer decides from the check's fresh state. A Task the subscription limit
// stopped is the limit restarts' (limit_reaper.py), never reported as
// failed; a stopped review's check is completed there once no restart
// follows it (restart.Reaper).
type Failures struct {
	Store  FailureStore
	Policy profile.Policy
	// Projects locate a PR run's repository.
	Projects []profile.Project
}

// Finished queues the finished run's lifecycle actions.
func (f *Failures) Finished(ctx context.Context, r store.ObservedRun, t kelos.Task) error {
	if t.LimitStop() {
		return nil
	}
	if slices.Contains(prRunFamilies, r.Family) {
		return f.prFinished(ctx, r, t.Phase())
	}
	if r.Family == run.PRReview {
		return f.reviewFinished(ctx, r, t)
	}
	if r.TaskID <= 0 || !slices.Contains(agentRunFamilies, r.Family) {
		return nil
	}
	actions := f.actions(r, t.Phase())
	if len(actions) == 0 {
		return nil
	}
	return f.Store.QueueRunActions(ctx, r.InboxID, run.VikunjaFailure, r.Project, actions)
}

// prFinished queues a finished PR run's action on its pull request: a
// failed run's notice, or a succeeded follow-up's mark-ready, which marks
// the pull request ready only if Gordon drafted it and no other follow-up
// on it is active or queued (decided when it is written). A failed or
// cancelled follow-up leaves its draft; a repeated observation of the run
// queues nothing more (the action's key names the run).
func (f *Failures) prFinished(ctx context.Context, r store.ObservedRun, phase string) error {
	repo := f.repository(r)
	if repo == "" {
		return nil
	}
	var a action.Action
	switch {
	case phase == kelos.PhaseFailed:
		a = action.Notice(action.PullRequest(repo, r.PR), notice.Failed, r.Name)
	case phase == kelos.PhaseSucceeded && r.Family == run.PRFollowUp:
		a = action.Ready(repo, r.PR, r.Name)
	default:
		return nil
	}
	return f.Store.QueueRunActions(ctx, r.InboxID, r.Family, r.Project, []action.Action{a})
}

// repository is the PR run's repository, "" when it has no pull request
// or its project none.
func (f *Failures) repository(r store.ObservedRun) string {
	if r.PR <= 0 {
		return ""
	}
	i := slices.IndexFunc(f.Projects, func(p profile.Project) bool { return p.Name == r.Project })
	if i < 0 {
		return ""
	}
	return f.Projects[i].Repository
}

// reviewFinished queues the completion of the check a finished review
// run may have left unfinished on the head it reviewed (it can end,
// succeeded or failed, without posting its review). Whether the check is
// still unfinished, and the head still the pull request's, is read when
// the action runs; a repeated observation of the run queues nothing more.
func (f *Failures) reviewFinished(ctx context.Context, r store.ObservedRun, t kelos.Task) error {
	repo := f.repository(r)
	if repo == "" || r.Reviewer == "" || r.HeadSHA == "" || !t.Finished() {
		return nil
	}
	ended := ""
	if t.Status != nil {
		ended = t.Status.CompletionTime
	}
	a := action.UnfinishedReview(repo, r.PR, route.ReviewCheckPrefix+r.Reviewer, r.HeadSHA, r.Name, ended)
	return f.Store.QueueRunActions(ctx, r.InboxID, r.Family, r.Project, []action.Action{a})
}

func (f *Failures) actions(r store.ObservedRun, phase string) []action.Action {
	if phase != kelos.PhaseFailed {
		return nil
	}
	target := action.VikunjaTask(r.TaskID)
	out := []action.Action{action.Notice(target, notice.Failed, r.Name)}
	if l := f.Policy.AgentErrorLabel; l != "" {
		out = append(out, action.New(action.AddLabel, target, l))
	}
	return out
}
