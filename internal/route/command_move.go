package route

import (
	"strconv"
	"strings"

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
// configuration does not name is rejected; the move is refused while its
// pull request is open (in review, or the fresh linked one open), which
// belongs to the old project's repository, and, for the owner's, while
// an agent run of the task is live (its Workspace is the old project's).
// An agent's move (agentMove) is not refused for a live run: the task's
// own agent moves its misfiled task from its run, and the move-task
// action waits for the task's agent runs to end (the lifecycle
// executor). A planning Session's move links its request to the move
// (planningMove). An archived task is refused before (runCommand).
func (r Router) cmdMove(res *commanded, c event.Command, t event.Task, st State, led Ledger) {
	fd, pr := &res.fd, st.PullRequest
	proj, ok := r.Config.ProjectNamed(c.Project)
	switch {
	case !ok:
		fd.Outcome, fd.Reason = Reject, ReasonUnknownProject
	case proj.ID == t.ProjectID:
		fd.Outcome, fd.Reason = Duplicate, ReasonSameProject
	case !agentMove(c) && len(liveRuns(t, led)) > 0:
		refuse(fd, ReasonRunActive)
	case inReview(led.TaskStatus(t.ID)) || pr != nil && pr.State == event.PullRequestOpen:
		refuse(fd, ReasonPROpen)
	default:
		a := action.New(action.MoveTask, action.Task(t.ID), strconv.FormatInt(proj.ID, 10))
		a.Key += ":" + c.Key
		a.Detail = proj.Name
		fd.Outcome, fd.Actions = Act, []action.Action{a}
		res.planning = planningMove(c, t, st.Planning, a)
	}
}

// agentMove reports a move an agent sent through Gordon's MCP server
// (event.AgentKeyPrefix, which the /v2/ API and the web app never send).
func agentMove(c event.Command) bool { return strings.HasPrefix(c.Key, event.AgentKeyPrefix) }

// planningMove is the planning write of a move a planning request's
// Session sent (c.PlanRequest) that acts with the move-task action a: the
// request, still t's latest and open (PlanningOpen), is linked to a, so
// the move, once made, re-plans the task in its new project
// (event.ReplanCommand). nil for any other move, a request the owner
// ended or replaced meanwhile, or a request that is itself Gordon's
// re-plan (event.IsReplanKey): each owner's plan-now re-plans once, so
// two Sessions that disagree on the project cannot bounce the task, a
// planning turn per hop.
func planningMove(c event.Command, t event.Task, p *PlanningState, a action.Action) *PlanningChange {
	if c.PlanRequest == "" || event.IsReplanKey(c.PlanRequest) || p == nil || p.Request != c.PlanRequest ||
		!p.In(PlanningOpen) {
		return nil
	}
	return &PlanningChange{Task: t.ID, Request: c.PlanRequest, Move: a.Key}
}
