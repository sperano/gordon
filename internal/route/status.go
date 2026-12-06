package route

import (
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Task statuses, the values of the task row's status (store.TaskStatus)
// and of its projection label.
const (
	StatusBacklog      = "backlog"
	StatusQueued       = "queued"
	StatusRunning      = "running"
	StatusWaitingOnYou = "waiting_on_you"
	StatusReview       = "review"
	StatusDone         = "done"
	StatusWontDo       = "wont_do"
)

// StatusLabelPrefix starts the one label that projects a task's status on
// its Vikunja card (`gordon:<status>`). Gordon writes it and nothing reads
// it: no decision depends on it, and the status derivation ignores it.
const StatusLabelPrefix = "gordon:"

// StatusLabel is the projection label of status.
func StatusLabel(status string) string { return StatusLabelPrefix + status }

// statuses are every task status, the only values a projection label
// carries.
var statuses = []string{StatusBacklog, StatusQueued, StatusRunning, StatusWaitingOnYou, StatusReview,
	StatusDone, StatusWontDo}

// IsStatusLabel reports a projection label, whatever its status: the
// prefix followed by a task status, so a person's own `gordon:` label
// (gordon:urgent) is never taken for one.
func IsStatusLabel(title string) bool {
	status, ok := strings.CutPrefix(title, StatusLabelPrefix)
	return ok && slices.Contains(statuses, status)
}

// TaskStatus is t's status, by precedence: won't do (its label), done,
// waiting on you (action-needed), review (the Review bucket or an open
// PR), queued (the queued label, or started with open blockers), running
// (in progress or in Doing), else backlog.
func TaskStatus(p profile.Policy, t event.Task) string {
	has := func(label string) bool { return label != "" && t.HasLabel(label) }
	in := func(bucket string) bool { return bucket != "" && t.InBucket(bucket) }
	started := has(p.InProgressLabel) || in(p.DoingBucket)
	switch {
	case t.HasLabel(WontDoLabel):
		return StatusWontDo
	case t.Done:
		return StatusDone
	case has(p.ActionNeededLabel):
		return StatusWaitingOnYou
	case in(p.ReviewBucket) || has(p.PROpenLabel):
		return StatusReview
	case has(p.QueuedLabel) || (started && len(t.OpenBlockers()) > 0):
		return StatusQueued
	case started:
		return StatusRunning
	default:
		return StatusBacklog
	}
}

// Projected reports whether t carries exactly status's projection label
// and no other projection label.
func Projected(t event.Task, status string) bool {
	want, found := StatusLabel(status), false
	for _, l := range t.Labels {
		switch {
		case l == want:
			found = true
		case IsStatusLabel(l):
			return false
		}
	}
	return found
}

// projection writes t's status label when its card does not show it: one
// project-status action, which the executor checks against the task's
// status when it runs, so an older decision's action never overwrites a
// newer status. It is no family of the decision: it routes nothing, so it
// changes no family's outcome nor the delivery's.
func (r Router) projection(proj profile.Project, t event.Task) *FamilyDecision {
	status := TaskStatus(r.Config.Policy, t)
	if Projected(t, status) {
		return nil
	}
	fd := r.family(run.VikunjaProjection, proj.Name)
	fd.Outcome = Act
	fd.Actions = []action.Action{action.New(action.ProjectStatus, action.VikunjaTask(t.ID), status)}
	return &fd
}
