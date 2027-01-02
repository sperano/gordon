package store

import (
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/route"
)

// Tasks' lanes besides the status lanes: the tasks awaiting the owner's
// go (TaskQuery.SplitApproval), the board's planning lane
// (TaskQuery.SplitPlanning), the tasks whose plan is being drafted, and
// its blocked lane (TaskQuery.SplitBlocked), the tasks waiting on another
// task, each limited and counted apart from their status's lane.

// BlockedLaneStatuses are the statuses whose tasks SplitBlocked moves to
// the blocked lane (the board's "starts after blockers"): a queued task,
// whose start waits for its blockers and then runs by itself. A backlog
// or waiting-on-you task stays in its status's lane whatever blocks it,
// as only the owner's start moves it on; a running task or one in review
// stays there too, its work under way.
var BlockedLaneStatuses = []TaskStatus{StatusQueued}

// Blocked reports whether q's SplitBlocked puts v in the blocked lane:
// a task of BlockedLaneStatuses with an open blocker or snoozed until its
// blockers settle, unless q puts it in the approval or the planning lane.
func (q TaskQuery) Blocked(v TaskView) bool {
	if !q.SplitBlocked || (q.SplitApproval && q.AwaitsApproval(v)) || q.Planning(v) {
		return false
	}
	return slices.Contains(BlockedLaneStatuses, v.Row.Status) && (v.OpenBlockers > 0 || v.Snooze.ForBlockers)
}

// AwaitsApproval reports whether q counts v as awaiting the owner's go:
// a proposed subtask, or, with PlanApproval, a task whose plan waits
// (with LeaveKeptPlans, unless it was kept for later).
func (q TaskQuery) AwaitsApproval(v TaskView) bool {
	return v.AwaitingApproval || (q.PlanApproval && v.PlanAwaitingApproval && !(q.LeaveKeptPlans && v.PlanKept))
}

// PlanningLaneStatuses are the statuses whose tasks SplitPlanning moves
// to the planning lane: the only ones a pending planning request leaves a
// task in (plan-now is refused on a task under way, and a start
// supersedes the request).
var PlanningLaneStatuses = []TaskStatus{StatusBacklog, StatusWaitingOnYou}

// Planning reports whether q's SplitPlanning puts v in the planning
// lane: a task of PlanningLaneStatuses whose planning request is under
// way, unless q puts it in the approval lane.
func (q TaskQuery) Planning(v TaskView) bool {
	if !q.SplitPlanning || (q.SplitApproval && q.AwaitsApproval(v)) {
		return false
	}
	return slices.Contains(PlanningLaneStatuses, v.Row.Status) && v.PlanningPending
}

// pendingPlanningStates is route.PlanningPending as a list of SQL string
// literals: the task_planning states of a request under way.
var pendingPlanningStates = sqlList(route.PlanningPending)

// planningPending is SQL true for a task t whose latest planning request
// is under way (TaskView.PlanningPending).
var planningPending = `EXISTS (SELECT 1 FROM task_planning pp_r WHERE pp_r.task_id = t.id
	AND pp_r.state IN (` + pendingPlanningStates + `))`

// planningLaneKey is the lane key tasksQuery gives the planning lane: no
// status's name, and neither the approval lane's empty one nor the
// blocked lane's.
const planningLaneKey = "~planning"

// lanePlanning is SQL true for a task t that Tasks puts in the planning
// lane (TaskQuery.Planning; $11 SplitPlanning), the approval lane aside:
// a status of PlanningLaneStatuses with a request under way (the planned
// CTE, read once).
var lanePlanning = `($11 AND t.status IN (` + quotedStatuses(PlanningLaneStatuses) + `)
	AND t.id IN (SELECT task_id FROM planned))`

// blockedLaneKey is the lane key tasksQuery gives the blocked lane: no
// status's name, and not the approval lane's empty one.
const blockedLaneKey = "~blocked"

// laneBlocked is SQL true for a task t that Tasks puts in the blocked
// lane (TaskQuery.Blocked; $9 SplitBlocked), the approval lane aside: a
// status of BlockedLaneStatuses with an open blocker (the blocked CTE,
// openBlockers' rule read once) or a snooze until its blockers settle.
var laneBlocked = `($9 AND t.status IN (` + quotedStatuses(BlockedLaneStatuses) + `)
	AND (t.snoozed_for_blockers OR t.id IN (SELECT task_id FROM blocked)))`

// quotedStatuses is statuses as a list of SQL string literals.
func quotedStatuses(statuses []TaskStatus) string {
	quoted := make([]string, len(statuses))
	for i, st := range statuses {
		quoted[i] = "'" + string(st) + "'"
	}
	return strings.Join(quoted, ", ")
}
