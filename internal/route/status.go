package route

import (
	"slices"
)

// Task statuses, the values of the task row's status (store.TaskStatus).
const (
	StatusBacklog      = "backlog"
	StatusQueued       = "queued"
	StatusRunning      = "running"
	StatusWaitingOnYou = "waiting_on_you"
	StatusReview       = "review"
	// StatusReadyToMerge is a task in review whose pull request's head the
	// readiness gate found ready to merge (the ready-to-merge verdict).
	StatusReadyToMerge = "ready_to_merge"
	StatusDone         = "done"
	StatusWontDo       = "wont_do"
)

// OpenStatuses are the statuses of a task not closed (done or won't do).
var OpenStatuses = []string{StatusBacklog, StatusQueued, StatusRunning, StatusWaitingOnYou, StatusReview,
	StatusReadyToMerge}

// reviewStatuses are the statuses of a task whose pull request is open
// for the owner: in review, or ready to merge.
var reviewStatuses = []string{StatusReview, StatusReadyToMerge}

// inReview reports a status of reviewStatuses.
func inReview(status string) bool { return slices.Contains(reviewStatuses, status) }

// idleStatuses are the open statuses with no run of Gordon's under way
// and no pull request in review: where a follow-up starts.
var idleStatuses = []string{StatusBacklog, StatusQueued, StatusWaitingOnYou}

// StatusChange sets a task row's status (tasks.status): Gordon's own
// decisions own it, and the store writes it in the decision's
// transaction.
type StatusChange struct {
	// TaskID is the task.
	TaskID int64  `json:"task_id"`
	Status string `json:"status"`
	// From limits the change to a row in one of these statuses; empty,
	// any row.
	From []string `json:"from,omitempty"`
	// UnlessWaking leaves a task waiting for its subtasks as it is: one
	// with a pending wake and no proposal waiting for the owner's go
	// stays running (the end of the run that asked for the wake).
	UnlessWaking bool `json:"unless_waking,omitempty"`
	// ReviewIfPROpen makes the change review instead of Status while the
	// task's agent pull request is open: the newest pull request event
	// of its transcript is an opening (the end of a follow-up run on a
	// pull request in review).
	ReviewIfPROpen bool `json:"review_if_pr_open,omitempty"`
	// Delete marks the row deleted (a delete command), whatever its
	// status: the board, the list and the inbox leave it out.
	Delete bool `json:"delete,omitempty"`
}

// change is a change of task's status to status, from the statuses from
// (any when none).
func change(task int64, status string, from ...string) *StatusChange {
	return &StatusChange{TaskID: task, Status: status, From: from}
}
