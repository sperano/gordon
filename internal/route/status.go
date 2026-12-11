package route

import (
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
)

// Task statuses, the values of the task row's status (store.TaskStatus)
// and of its projection label.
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

// StatusLabelPrefix starts the one label that projects a task's status on
// its Vikunja card (`gordon:<status>`). Gordon writes it and nothing reads
// it but the projection itself, to skip a write the card already shows.
const StatusLabelPrefix = "gordon:"

// StatusLabel is the projection label of status.
func StatusLabel(status string) string { return StatusLabelPrefix + status }

// statuses are every task status, the only values a projection label
// carries.
var statuses = []string{StatusBacklog, StatusQueued, StatusRunning, StatusWaitingOnYou, StatusReview,
	StatusReadyToMerge, StatusDone, StatusWontDo}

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

// IsStatusLabel reports a projection label, whatever its status: the
// prefix followed by a task status, so a person's own `gordon:` label
// (gordon:urgent) is never taken for one.
func IsStatusLabel(title string) bool {
	status, ok := strings.CutPrefix(title, StatusLabelPrefix)
	return ok && slices.Contains(statuses, status)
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

// Shown is the status t's card shows: the status of its one projection
// label, "" when it has none or several.
func Shown(t event.Task) string {
	shown := ""
	for _, l := range t.Labels {
		if !IsStatusLabel(l) {
			continue
		}
		if shown != "" {
			return ""
		}
		shown = strings.TrimPrefix(l, StatusLabelPrefix)
	}
	return shown
}

// StatusChange sets a task row's status (tasks.status): Gordon's own
// decisions own it, and the store writes it in the decision's
// transaction, then projects it on the card.
type StatusChange struct {
	// TaskID is the Vikunja task.
	TaskID int64  `json:"task_id"`
	Status string `json:"status"`
	// From limits the change to a row in one of these statuses; empty,
	// any row.
	From []string `json:"from,omitempty"`
	// Seed creates the row of a task the task sync has not seen yet, in
	// Status; nil changes an existing row only.
	Seed *TaskSeed `json:"seed,omitempty"`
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

// TaskSeed is what a new task row needs besides its status; the task
// sync fills the rest (agent, flags, relations) on its next pass.
type TaskSeed struct {
	Project string       `json:"project"`
	Title   string       `json:"title"`
	Mode    profile.Mode `json:"mode"`
}

// Card is what a task's card shows of its status: the store compares it
// with the row's status and projects the row's when they differ.
type Card struct {
	TaskID int64 `json:"task_id"`
	// Shown is the status of the card's one projection label, "" for
	// none or several (Shown).
	Shown string `json:"shown,omitempty"`
}

// card is t's card, which every decision of a configured task's update
// carries, so a card that lost or never got its label is projected again.
func card(t event.Task) *Card { return &Card{TaskID: t.ID, Shown: Shown(t)} }

// seed is t's row seed, as a task of proj.
func (r Router) seed(proj profile.Project, t event.Task) *TaskSeed {
	return &TaskSeed{Project: proj.Name, Title: t.Title, Mode: r.TaskMode(proj, t)}
}

// change is a change of task's status to status, from the statuses from
// (any when none).
func change(task int64, status string, from ...string) *StatusChange {
	return &StatusChange{TaskID: task, Status: status, From: from}
}
