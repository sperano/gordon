package route

import (
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/pushtask"
	"github.com/sperano/gordon/internal/run"
)

// Push-trigger reasons.
const (
	// ReasonPushNotABranch ignores a push of a ref that is no branch (a
	// tag).
	ReasonPushNotABranch = "push-not-a-branch"
	// ReasonPushDeleted ignores a push that deleted its branch.
	ReasonPushDeleted = "push-deleted"
	// ReasonPushNotMatched ignores a push to a rule's or a catalogued
	// image's repository that neither takes: another branch, or no
	// changed file matching a rule's paths or an image's file patterns.
	ReasonPushNotMatched = "push-not-matched"
	// ReasonPushTaskCurrent ignores a done push task whose branch has not
	// moved past its commit with a change matching the rule's paths.
	ReasonPushTaskCurrent = "push-task-current"
)

// PushHead is a rule's branch as a catch-up reads it: its head commit
// and the files changed from the done task's commit to it. Truncated is
// a change listing that may miss files (GitHub lists at most 300), which
// counts as touching the rule's paths.
type PushHead struct {
	SHA       string   `json:"sha"`
	Files     []string `json:"files,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
}

// touches reports a change that may touch the rule's paths.
func (h PushHead) touches(rule profile.PushTask) bool {
	return h.Truncated || anyMatch(rule.Paths, h.Files)
}

// push routes a verified push to the push-trigger rules it matches and
// to the image builds it asks for (pushBuilds). A rule matches when it
// is on the pushed repository, its branch is the pushed branch and its
// paths match a changed file, or any rule of the branch when the payload
// lists GitHub's maximum of commits (its files may miss a match): one
// create-push-task action each. The signed payload is the push itself,
// never stale: a commit and its files do not change. Whether an undone
// task of the rule already exists is fresh Vikunja state the create
// action checks when it writes, under a lock on the project, so two
// pushes never create two tasks.
func (r Router) push(ev event.Event, st State) Decision {
	gh := ev.GitHub
	rules := r.Config.PushTasksOn(gh.Repository)
	if len(rules) == 0 && len(r.pushImages(gh.Repository)) == 0 {
		return Decision{Outcome: Ignore, Reason: ReasonNotRouted}
	}
	p := *gh.Push
	switch {
	case !p.Valid():
		return Decision{Outcome: Reject, Reason: ReasonMalformed}
	case p.Branch() == "":
		return Decision{Outcome: Ignore, Reason: ReasonPushNotABranch}
	case p.Deleted || strings.Trim(p.After, "0") == "":
		return Decision{Outcome: Ignore, Reason: ReasonPushDeleted}
	}
	var out []FamilyDecision
	for _, rule := range rules {
		if rule.Branch != p.Branch() || !(p.Truncated || anyMatch(rule.Paths, p.Files)) {
			continue
		}
		out = append(out, r.createPushTask(run.PushTask, rule, p.After))
	}
	if fd, ok := r.pushBuilds(ev, st.PushChanges); ok {
		out = append(out, fd)
	}
	if len(out) == 0 {
		return Decision{Outcome: Ignore, Reason: ReasonPushNotMatched}
	}
	return Decision{Families: out}
}

// createPushTask is a family creating the rule's task for the commit.
func (r Router) createPushTask(f run.Family, rule profile.PushTask, sha string) FamilyDecision {
	fd := r.family(f, "")
	if proj, ok := r.Config.Project(rule.ProjectID); ok {
		fd.Project = proj.Name
	}
	fd.Outcome = Act
	fd.Actions = []action.Action{action.PushTask(rule.ProjectID, rule.Name, sha)}
	return fd
}

// PushTaskMark is the rule and commit of a fresh task a push-trigger
// rule created: its mark names a configured rule of the task's project,
// and Gordon's own Vikunja user created it, so a mark pasted into anyone
// else's task counts for nothing.
func (r Router) PushTaskMark(t event.Task) (profile.PushTask, pushtask.Mark, bool) {
	p := r.Config.Policy
	if p.VikunjaServiceUser == "" || t.CreatedBy != p.VikunjaServiceUser {
		return profile.PushTask{}, pushtask.Mark{}, false
	}
	m, ok := pushtask.Parse(t.Description)
	if !ok {
		return profile.PushTask{}, pushtask.Mark{}, false
	}
	rule, ok := r.Config.PushTaskNamed(m.Rule)
	if !ok || rule.ProjectID != t.ProjectID {
		return profile.PushTask{}, pushtask.Mark{}, false
	}
	return rule, m, true
}

// CatchUpTask reports a fresh task whose catch-up reads its rule's
// branch: a done task a rule created.
func (r Router) CatchUpTask(t event.Task) bool {
	_, _, ok := r.PushTaskMark(t)
	return ok && t.Done
}

// pushCatchUp creates the next task of a rule once its task is done
// (merge-close) and the branch moved past the commit the task recorded
// with a change the rule's paths match: the pushes the task's agent may
// have missed. A task that is not a done push task decides nothing.
func (r Router) pushCatchUp(t event.Task, head *PushHead) (FamilyDecision, bool) {
	if !r.CatchUpTask(t) {
		return FamilyDecision{}, false
	}
	rule, mark, _ := r.PushTaskMark(t)
	fd := r.family(run.PushTaskCatchUp, "")
	switch {
	case head == nil:
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
		return fd, true
	case head.SHA == mark.SHA || !head.touches(rule):
		fd.Outcome, fd.Reason = Ignore, ReasonPushTaskCurrent
		if proj, ok := r.Config.Project(rule.ProjectID); ok {
			fd.Project = proj.Name
		}
		return fd, true
	}
	return r.createPushTask(run.PushTaskCatchUp, rule, head.SHA), true
}
