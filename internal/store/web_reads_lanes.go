package store

import (
	"slices"
	"strings"
)

// Tasks' lanes besides the status lanes: the tasks awaiting the owner's
// go (TaskQuery.SplitApproval) and the board's blocked lane
// (TaskQuery.SplitBlocked), the tasks waiting on another task, each
// limited and counted apart from their status's lane.

// BlockedLaneStatuses are the statuses whose tasks SplitBlocked moves to
// the blocked lane: those waiting on the owner or the scheduler, where an
// open blocker holds the next step. A running task or one in review
// stays in its status's lane, its work under way whatever blocks it.
var BlockedLaneStatuses = []TaskStatus{StatusBacklog, StatusQueued, StatusWaitingOnYou}

// Blocked reports whether q's SplitBlocked puts v in the blocked lane:
// a task of BlockedLaneStatuses with an open blocker or snoozed until its
// blockers settle, unless q puts it in the approval lane.
func (q TaskQuery) Blocked(v TaskView) bool {
	if !q.SplitBlocked || (q.SplitApproval && q.AwaitsApproval(v)) {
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
