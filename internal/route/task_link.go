package route

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

const closedAction = "closed"

// taskLink decides the model-free writes that tie an agent PR to its
// Vikunja task: pr-open on opened/reopened (pr_open.py) and merge-close
// on closed (merge_close.py), with the task's status change. It applies
// only to an allowed author's PR on a kelos/vikunja-<id> branch.
func (r Router) taskLink(ev event.Event, proj profile.Project, st State) (FamilyDecision, *StepBinding, *StatusChange, bool) {
	fd, bind, linked := r.link(ev, proj, st)
	if !linked || st.Task == nil || st.Task.Done {
		return fd, bind, nil, linked
	}
	merged := ev.GitHub.PullRequest.Merged || (st.PullRequest != nil && st.PullRequest.Merged)
	return fd, bind, linkStatus(st.Task.ID, fd, bind, merged), true
}

// link is taskLink's family and binding.
func (r Router) link(ev event.Event, proj profile.Project, st State) (FamilyDecision, *StepBinding, bool) {
	if !r.linksTask(ev) {
		return FamilyDecision{}, nil, false
	}
	sent := ev.GitHub.PullRequest
	taskID, _ := run.TaskIDFromBranch(sent.HeadRef)
	fd := r.family(run.MergeClose, proj.Name)
	if slices.Contains(openActions, ev.Action) {
		fd = r.family(run.PROpen, proj.Name)
	}
	if st.Task == nil || st.Task.ID != taskID {
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
		return fd, nil, true
	}
	if fd.Family == run.PROpen {
		r.prOpen(&fd, sent, *st.PullRequest, *st.Task)
		return fd, nil, true
	}
	return fd, r.mergeClose(&fd, sent, *st.PullRequest, *st.Task, st.Steps), true
}

// linksTask reports whether the delivery is a pr-open or merge-close
// action on an allowed author's kelos/vikunja-<id> branch.
func (r Router) linksTask(ev event.Event) bool {
	sent := ev.GitHub.PullRequest
	_, ok := run.TaskIDFromBranch(sent.HeadRef)
	return ok && slices.Contains(r.Config.Policy.PullRequestAuthors, sent.Author) &&
		(slices.Contains(openActions, ev.Action) || ev.Action == closedAction)
}

func prRef(pr event.PullRequest) string { return fmt.Sprintf("%s#%d", pr.Repository, pr.Number) }

// prOpen labels the task `pr open`, moves it to Review unless it is done,
// and announces the PR once.
func (r Router) prOpen(fd *FamilyDecision, sent, pr event.PullRequest, t event.Task) {
	if pr.State != event.PullRequestOpen {
		fd.Outcome, fd.Reason = Stale, ReasonPullRequestClosed
		return
	}
	p, target := r.Config.Policy, action.VikunjaTask(t.ID)
	if !t.HasLabel(p.PROpenLabel) {
		fd.Actions = append(fd.Actions, action.New(action.AddLabel, target, p.PROpenLabel))
	}
	if !t.Done && !t.InBucket(p.ReviewBucket) {
		fd.Actions = append(fd.Actions, action.New(action.MoveBucket, target, p.ReviewBucket))
	}
	fd.Actions = append(fd.Actions, action.Notice(target, NoticePROpen, prRef(sent)))
	fd.Outcome = Act
}

// mergeClose finishes the task of a merged PR with no post-merge steps
// declared (done, lifecycle labels off, the merged notice once, then the
// task's after-merge steps reposted, if it lists any) or clears the PR
// labels of one closed unmerged; a PR reopened since is stale. A merge
// cannot be undone, so the PR is merged when the delivery or the fresh
// PR says so: a late unmerged-close delivery of a PR merged since is
// handled as the merge. A merged PR whose task declared post-merge steps
// binds them to its merge commit instead of finishing the task: the steps family finishes
// it once they ran (postMergeSteps), and until then only the PR labels
// come off.
func (r Router) mergeClose(fd *FamilyDecision, sent, pr event.PullRequest, t event.Task, steps *Steps) *StepBinding {
	if pr.State == event.PullRequestOpen {
		fd.Outcome, fd.Reason = Stale, ReasonReopened
		return nil
	}
	p, target := r.Config.Policy, action.VikunjaTask(t.ID)
	labels, merged := p.CloseLabels, sent.Merged || pr.Merged
	bind := merged && steps != nil && len(steps.Declared) > 0
	if bind && !mergeCommit.MatchString(pr.MergeSHA) {
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
		return nil
	}
	if merged && !bind {
		labels = p.MergeCloseLabels
		if !t.Done {
			fd.Actions = append(fd.Actions, action.New(action.MarkDone, target, ""))
		}
	}
	for _, l := range labels {
		if t.HasLabel(l) {
			fd.Actions = append(fd.Actions, action.New(action.RemoveLabel, target, l))
		}
	}
	if merged {
		note := action.Notice(target, NoticeMerged, prRef(sent))
		steps := action.Notice(target, NoticeMergeSteps, prRef(sent)).WaitFor(note)
		fd.Actions = append(fd.Actions, note, steps)
	}
	fd.Outcome = Act
	if !bind {
		return nil
	}
	return &StepBinding{TaskID: t.ID, SHA: pr.MergeSHA, Repository: pr.Repository, PR: pr.Number}
}

// mergeCommit is a full commit SHA, as post_merge_steps.merge_sha holds.
var mergeCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)
