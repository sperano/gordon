package route

import (
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
)

// ReasonNotReadyToMerge refuses a merge of a task that is not ready to
// merge, or whose pull request's fresh head is not the one the
// readiness gate announced ready (a push since).
const ReasonNotReadyToMerge = "not-ready-to-merge"

// cmdMerge is the owner's merge: the task's open pull request merged
// now, pinned to its fresh head, once the readiness gate found that
// head ready to merge (the task ready to merge, and its thread holding
// the head's ready-to-merge notice). A task whose auto merge is on is
// refused: its readiness family merges it. GitHub's branch protection
// still applies, and a refusal is reported on the task.
func (r Router) cmdMerge(fd *FamilyDecision, t event.Task, st State, led Ledger) {
	p, pr := r.Config.Policy, st.PullRequest
	switch {
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case r.autoMergeOn() && t.LabelBy(p.AutoMergeLabel, p.AutoMergeLabelCreator):
		refuse(fd, ReasonAutoMergeSet)
	case pr == nil:
		refuse(fd, ReasonNoPullRequest)
	case pr.State != event.PullRequestOpen:
		refuse(fd, ReasonPullRequestClosed)
	case pr.Draft:
		refuse(fd, ReasonDraft)
	case !readyHead(t, *pr, st, led):
		refuse(fd, ReasonNotReadyToMerge)
	default:
		merge := action.New(action.MergeNow, action.PullRequest(pr.Repository, pr.Number), pr.HeadSHA)
		merge.Detail = strconv.FormatInt(t.ID, 10)
		fd.Outcome, fd.Actions = Act, []action.Action{merge}
	}
}

// readyHead reports task t ready to merge with pr's fresh head the one
// its ready-to-merge notice announced.
func readyHead(t event.Task, pr event.PullRequest, st State, led Ledger) bool {
	head := notice.Head{Repo: pr.Repository, Number: pr.Number, SHA: pr.HeadSHA}
	return led.TaskStatus(t.ID) == StatusReadyToMerge &&
		notice.HeadPosted(st.Comments, action.Task(t.ID), notice.Ready, head)
}
