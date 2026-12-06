// Package tasksync fills Gordon's typed task rows (store.TaskRow) from
// Vikunja: every pass derives each open task's status, mode, agent, flags
// and relations from its labels, buckets and assignees, and closes the
// rows of tasks that left the open listing. It is the backfill of
// nextgen Gordon M1.1 and keeps the rows current until Gordon owns the
// state and Vikunja becomes its projection.
package tasksync

import (
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// Labels the derivation reads that no routing policy field names; the
// won't-do label is the one a close command writes.
const (
	WontDoLabel      = route.WontDoLabel
	LocalLabel       = "local"
	ManualStepsLabel = "manual steps after merge"
)

// taskModes maps the mode a task's start runs in to its task mode.
var taskModes = map[profile.Mode]store.TaskMode{
	profile.ModeImplement:    store.ModeDo,
	profile.ModeDiscuss:      store.ModeDiscuss,
	profile.ModeOps:          store.ModeOps,
	profile.ModeAWSApply:     store.ModeAWSApply,
	profile.ModeAnsibleApply: store.ModeAnsibleApply,
}

// Derive is the task row and relations of t, a task of proj. Effort is
// left empty: Vikunja has no per-task effort, so a new task takes its
// project's default and an existing one keeps its own (store.SyncTasks).
func Derive(cfg profile.Config, proj profile.Project, t event.Task) (store.TaskRow, []store.TaskRelation) {
	row := store.TaskRow{
		VikunjaID: t.ID, Project: proj.Name, Title: t.Title,
		Status: Status(cfg.Policy, t), Mode: taskModes[route.Router{Config: cfg}.TaskMode(proj, t)], Agent: Agent(cfg, t),
		Local: t.HasLabel(LocalLabel), ManualSteps: t.HasLabel(ManualStepsLabel),
	}
	return row, Relations(t)
}

// Status is t's status, by precedence: won't do (its label), done,
// waiting on you (action-needed), review (the Review bucket or an open
// PR), queued (the queued label, or started with open blockers), running
// (in progress or in Doing), else backlog.
func Status(p profile.Policy, t event.Task) store.TaskStatus {
	has := func(label string) bool { return label != "" && t.HasLabel(label) }
	in := func(bucket string) bool { return bucket != "" && t.InBucket(bucket) }
	started := has(p.InProgressLabel) || in(p.DoingBucket)
	switch {
	case t.HasLabel(WontDoLabel):
		return store.StatusWontDo
	case t.Done:
		return store.StatusDone
	case has(p.ActionNeededLabel):
		return store.StatusWaitingOnYou
	case in(p.ReviewBucket) || has(p.PROpenLabel):
		return store.StatusReview
	case has(p.QueuedLabel) || (started && len(t.OpenBlockers()) > 0):
		return store.StatusQueued
	case started:
		return store.StatusRunning
	default:
		return store.StatusBacklog
	}
}

// Agent is t's first assignee that is an agent variant, "" for none.
func Agent(cfg profile.Config, t event.Task) string {
	for _, a := range t.Assignees {
		if cfg.IsAgent(a) {
			return a
		}
	}
	return ""
}

// Relations are t's relations, both directions Vikunja lists folded into
// the stored kinds: its parents and subtasks as parent relations, what it
// waits for and what waits for it as blocked-by relations, and its
// related tasks.
func Relations(t event.Task) []store.TaskRelation {
	var out []store.TaskRelation
	add := func(task int64, kind store.RelationKind, other int64) {
		out = append(out, store.TaskRelation{Task: task, Kind: kind, Other: other})
	}
	r := t.Relations
	for _, p := range r.Parents {
		add(t.ID, store.RelationParent, p.ID)
	}
	for _, s := range r.Subtasks {
		add(s.ID, store.RelationParent, t.ID)
	}
	for _, b := range r.BlockedBy {
		add(t.ID, store.RelationBlockedBy, b.ID)
	}
	for _, b := range r.Blocking {
		add(b.ID, store.RelationBlockedBy, t.ID)
	}
	for _, o := range r.Related {
		add(t.ID, store.RelationRelated, o.ID)
	}
	return out
}
