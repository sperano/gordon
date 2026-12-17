package route

import (
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Pull-request routing reasons.
const (
	ReasonDraft       = "draft"
	ReasonSkipBranch  = "skip-branch"
	ReasonSkipAuthor  = "skip-author"
	ReasonHeadMoved   = "head-moved"
	ReasonReopened    = "pull-request-reopened"
	ReasonNoReviewers = "no-reviewers"
	// ReasonBaseUpdate is a push that only brought in the base (Gordon's
	// branch update): the reviewed head's review checks are carried.
	ReasonBaseUpdate = "base-update"
)

// actionReady takes a PR out of draft; actionSynchronize is a push to it.
const (
	actionReady       = "ready_for_review"
	actionSynchronize = "synchronize"
)

// reviewActions start reviews (prReview.actions).
var reviewActions = []string{"opened", actionSynchronize, actionReady}

// openActions link a new agent PR to its task (mergespawners.yaml).
var openActions = []string{"opened", "reopened"}

// skipBranches are the head-branch prefixes of the image-build and
// onboarding PRs, which get skipped review checks when their head is in
// the PR's own repository.
var skipBranches = []string{"image-build/", "onboard/"}

// ReviewCheckPrefix names a reviewer's required check, review/<reviewer>.
const ReviewCheckPrefix = "review/"

func (r Router) pullRequest(ev event.Event, st State, led Ledger) Decision {
	proj, ok := r.Config.PRProject(ev.GitHub.Repository)
	if !ok {
		return Decision{Outcome: Ignore, Reason: ReasonRepositoryNotConfigured}
	}
	switch ev.Action {
	case event.ActionConflict:
		return r.conflict(ev, st, led)
	case event.ActionSiblingResolve:
		return r.siblingResolve(ev, st, led)
	case event.ActionReadiness:
		if !ev.GitHub.Synthetic {
			return Decision{Outcome: Ignore, Reason: ReasonActionNotRouted}
		}
		return r.readiness(ev, st, led, "")
	}
	reviews := slices.Contains(reviewActions, ev.Action)
	rule, major := r.majorEvent(ev)
	if !reviews && !major && !r.linksTask(ev) {
		return Decision{Outcome: Ignore, Reason: ReasonActionNotRouted}
	}
	if st.PullRequest == nil {
		return Decision{Outcome: Retry, Reason: ReasonStateUnavailable}
	}
	var out []FamilyDecision
	if reviews {
		out = append(out, r.review(ev, proj, st, led))
	}
	fd, bind, status, linked := r.taskLink(ev, proj, st)
	if linked {
		out = append(out, fd)
	}
	if major {
		out = append(out, r.majorTask(rule, *st.PullRequest))
	}
	if len(out) == 0 {
		return Decision{Outcome: Ignore, Reason: ReasonActionNotRouted}
	}
	dec := Decision{Families: out, StatusChange: status}
	if bind != nil {
		// The steps family decides the task again once the binding is
		// recorded: the steps wait for the owner's go from then on.
		dec.BindSteps = bind
		dec.Requeue = []Requeue{{TaskID: bind.TaskID, ProjectID: st.Task.ProjectID, Depth: 1}}
	}
	return dec
}

// review schedules one review run per applicable reviewer
// (reviewspawners.yaml), or skipped checks for a skipped PR (review_skip.py).
// The author is read from the fresh PR; the head branch, its repository
// and the SHA the skipped checks name are the delivery's.
// A ready_for_review whose head moved reviews the fresh head: the
// synchronize for that head may have been sent while the PR was a draft,
// so no other delivery would start its review. The review runs wait for
// the pull request's linked task, whose row's choices select their
// cores and memory.
func (r Router) review(ev event.Event, proj profile.Project, st State, led Ledger) FamilyDecision {
	p, sent, pr := r.Config.Policy, ev.GitHub.PullRequest, *st.PullRequest
	fd := r.family(run.PRReview, proj.Name)
	switch {
	case slices.Contains(p.ReviewSkipAuthors, pr.Author):
		r.skipChecks(&fd, sent, ReasonSkipAuthor, SkipByAuthor+pr.Author)
	case !slices.Contains(p.PullRequestAuthors, pr.Author):
		fd.Outcome, fd.Reason = Reject, ReasonAuthorNotAllowed
	case sent.Draft:
		fd.Outcome, fd.Reason = Ignore, ReasonDraft
	case skipBranch(sent) != "":
		r.skipChecks(&fd, sent, ReasonSkipBranch, SkipByBranch+skipBranch(sent))
	case pr.State != event.PullRequestOpen:
		fd.Outcome, fd.Reason = Stale, ReasonPullRequestClosed
	case pr.HeadSHA != sent.HeadSHA && (ev.Action != actionReady || pr.Draft):
		fd.Outcome, fd.Reason = Stale, ReasonHeadMoved
	case pr.Draft:
		fd.Outcome, fd.Reason = Stale, ReasonDraft
	case r.carryReviews(&fd, proj, pr, st.BaseUpdate):
	default:
		if t, ok := prTask(&fd, pr, st); ok {
			r.reviewRuns(&fd, proj, pr, t.GordonID(), led)
		}
	}
	return fd
}

// carryReviews posts, on a head that is Gordon's branch update of a
// reviewed head (bu), each review check the pull request expects as
// skipped, when every one of them passed on that head: a push that only
// brings in the base starts no reviewer. A head whose reviews did not
// all pass (a review under way, a failure) is reviewed again.
func (r Router) carryReviews(fd *FamilyDecision, proj profile.Project, pr event.PullRequest, bu *BaseUpdate) bool {
	if bu == nil {
		return false
	}
	reviewers := r.reviewers(proj, pr.Files)
	latest := latestRuns(bu.Checks)
	for _, rv := range reviewers {
		c, ok := latest[ReviewCheckPrefix+rv.Name]
		if !ok || c.Status != event.CheckRunCompleted || !slices.Contains(acceptable, c.Conclusion) {
			return false
		}
	}
	if len(reviewers) == 0 {
		return false
	}
	fd.Outcome, fd.Reason = Act, ReasonBaseUpdate
	target := action.PullRequest(pr.Repository, pr.Number)
	for _, rv := range reviewers {
		a := action.New(action.SkippedChecks, target, ReviewCheckPrefix+rv.Name+"@"+pr.HeadSHA)
		a.Detail = SkipByBase + bu.From
		fd.Actions = append(fd.Actions, a)
	}
	return true
}

func (r Router) reviewRuns(fd *FamilyDecision, proj profile.Project, pr event.PullRequest, gordonID int64, led Ledger) {
	dups, active := 0, 0
	reviewers := r.reviewers(proj, pr.Files)
	for _, rv := range reviewers {
		id := run.Identity{Family: run.PRReview, Project: proj.Name, Workspace: proj.Workspace,
			Variant: rv.Variant, Reviewer: rv.Name, PR: pr.Number, HeadSHA: pr.HeadSHA, HeadRef: pr.HeadRef,
			GordonTaskID: gordonID}
		if reason, _, dup := existing(led, id); dup {
			dups++
			if reason == ReasonRunActive {
				active++
			}
			continue
		}
		rn, ok := r.resolved(fd, id, profile.Request{Project: proj.Name, Variant: rv.Variant,
			Mode: profile.ModeReview, Effort: rv.Effort})
		if !ok {
			fd.Runs, fd.Actions = nil, nil
			return
		}
		fd.Runs = append(fd.Runs, rn)
		target := action.KelosTask(KelosNamespace, rn.Name)
		submit := action.New(action.SubmitTask, target, "")
		fd.Actions = append(fd.Actions, submit, action.New(action.SupersedeReviews, target, "").WaitFor(submit))
	}
	fd.Outcome = Dispatch
	switch {
	case len(reviewers) == 0:
		fd.Outcome, fd.Reason = Ignore, ReasonNoReviewers
	case dups < len(reviewers):
	case active == dups:
		fd.Outcome, fd.Reason = Duplicate, ReasonRunActive
	default:
		fd.Outcome, fd.Reason = Duplicate, ReasonRunExists
	}
}

// reviewers are the common reviewers plus each of the project's stack
// reviewers whose file patterns match a changed file.
func (r Router) reviewers(proj profile.Project, files []string) []profile.Reviewer {
	out := slices.Clone(r.Config.CommonReviewer)
	for _, stack := range proj.AgentConfigs {
		rv, ok := r.Config.StackReviewers[stack]
		if ok && anyMatch(rv.FilePatterns, files) {
			out = append(out, rv)
		}
	}
	return out
}

// requiredChecks are the review checks GitHub requires on every PR: those
// of the reviewers without file patterns.
func (r Router) requiredChecks() []string {
	var out []string
	for _, rv := range r.Config.CommonReviewer {
		if len(rv.FilePatterns) == 0 {
			out = append(out, ReviewCheckPrefix+rv.Name)
		}
	}
	return out
}

// Skipped-check details: why the PR is not reviewed, which the check's
// summary names (review_skip.skip_reason).
const (
	SkipByAuthor = "author:"
	SkipByBranch = "branch:"
	// SkipByBase is a base-only push: its value is the reviewed head.
	SkipByBase = "base:"
)

// skipChecks posts each required review check as skipped on the head;
// the action's detail is the skip reason its summary names.
func (r Router) skipChecks(fd *FamilyDecision, pr event.PullRequest, reason, why string) {
	fd.Outcome, fd.Reason = Act, reason
	target := action.PullRequest(pr.Repository, pr.Number)
	for _, check := range r.requiredChecks() {
		a := action.New(action.SkippedChecks, target, check+"@"+pr.HeadSHA)
		a.Detail = why
		fd.Actions = append(fd.Actions, a)
	}
}

// skipBranch is the image-build or onboarding prefix of the PR's head
// branch when that branch is in the PR's own repository, "" otherwise: a
// fork's branch of that name is reviewed.
func skipBranch(pr event.PullRequest) string {
	if pr.HeadRepo != pr.Repository {
		return ""
	}
	for _, prefix := range skipBranches {
		if strings.HasPrefix(pr.HeadRef, prefix) {
			return prefix
		}
	}
	return ""
}
