package route

import (
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/renovate"
	"github.com/sperano/gordon/internal/run"
)

// Renovate major-task reasons.
const (
	// ReasonMajorNotRenovate ignores a pull request whose fresh author is
	// not the rule's.
	ReasonMajorNotRenovate = "major-task-author"
	// ReasonMajorNoLabel ignores a pull request whose fresh labels lack
	// the rule's.
	ReasonMajorNoLabel = "major-task-no-label"
	// ReasonMajorNoUpdate ignores a pull request whose body lists no
	// major update Gordon can read.
	ReasonMajorNoUpdate = "major-task-no-update"
)

// majorActions may carry a new major update: a pull request opened, its
// major label added, or its title and body edited (Renovate retargets an
// open pull request in place).
var majorActions = []string{"opened", "reopened", "labeled", "edited"}

// majorEvent reports a delivery the repository's major-task rule may
// act on, from the delivery's own author and labels: a pull request
// another author opened, or one without the label (Renovate adds it
// after opening, and its labeled delivery follows), reads nothing.
func (r Router) majorEvent(ev event.Event) (profile.MajorTask, bool) {
	sent := ev.GitHub.PullRequest
	rule, ok := r.Config.MajorTaskOn(ev.GitHub.Repository)
	if !ok || !slices.Contains(majorActions, ev.Action) || sent.Author != rule.Author || !sent.HasLabel(rule.Label) {
		return profile.MajorTask{}, false
	}
	return rule, true
}

// majorTask queues one create-major-task action per major update the
// fresh pull request lists. Whether a task for the update exists is
// fresh Vikunja state the action checks when it writes, under a lock on
// the project: a redelivery, the labeled delivery after the opened one or
// a rebase creates nothing new.
func (r Router) majorTask(rule profile.MajorTask, pr event.PullRequest) FamilyDecision {
	fd := r.family(run.RenovateMajorTask, "")
	if proj, ok := r.Config.Project(rule.ProjectID); ok {
		fd.Project = proj.Name
	}
	updates := renovate.Updates(pr.Body)
	switch {
	case pr.Author != rule.Author:
		fd.Outcome, fd.Reason = Ignore, ReasonMajorNotRenovate
	case !pr.HasLabel(rule.Label):
		fd.Outcome, fd.Reason = Ignore, ReasonMajorNoLabel
	case pr.State != event.PullRequestOpen:
		fd.Outcome, fd.Reason = Stale, ReasonPullRequestClosed
	case len(updates) == 0:
		fd.Outcome, fd.Reason = Ignore, ReasonMajorNoUpdate
	default:
		fd.Outcome = Act
		for _, u := range updates {
			fd.Actions = append(fd.Actions, action.MajorTask(rule.ProjectID, rule.Repository, pr.Number, u.Key()))
		}
	}
	return fd
}
