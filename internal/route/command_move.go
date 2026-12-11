package route

import (
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

// Move refusal reasons.
const (
	// ReasonUnknownProject rejects a move to a project the routing
	// configuration does not name.
	ReasonUnknownProject = "unknown-project"
	// ReasonSameProject is a move to the project the task is in.
	ReasonSameProject = "same-project"
)

// cmdMove moves the task to the configured project c.Project: a
// move-task action whose key ends with the command's, so every command
// is its own write and a redelivered one writes once. A project the
// configuration does not name is rejected; the move is refused while an
// agent run of the task is live (its Workspace is the old project's) and
// while its pull request is open (in review, or the fresh linked one
// open), which belongs to the old project's repository. An archived task
// is refused before (runCommand).
func (r Router) cmdMove(fd *FamilyDecision, c event.Command, t event.Task, pr *event.PullRequest, led Ledger) {
	proj, ok := r.Config.ProjectNamed(c.Project)
	switch {
	case !ok:
		fd.Outcome, fd.Reason = Reject, ReasonUnknownProject
	case proj.VikunjaID == t.ProjectID:
		fd.Outcome, fd.Reason = Duplicate, ReasonSameProject
	case len(liveRuns(t, led)) > 0:
		refuse(fd, ReasonRunActive)
	case inReview(led.TaskStatus(t.ID)) || pr != nil && pr.State == event.PullRequestOpen:
		refuse(fd, ReasonPROpen)
	default:
		a := action.New(action.MoveTask, action.VikunjaTask(t.ID), strconv.FormatInt(proj.VikunjaID, 10))
		a.Key += ":" + c.Key
		a.Detail = proj.Name
		fd.Outcome, fd.Actions = Act, []action.Action{a}
	}
}
