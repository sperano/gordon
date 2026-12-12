// Package tasksync fills Gordon's typed task rows (store.TaskRow) from
// Vikunja: every pass derives each open task's mode, agent, flags and
// relations from its labels, creator and assignees, and closes the rows
// of tasks that left the open listing (done, or won't do when done with
// the Won't Do label, gone or moved out). It never derives a status:
// Gordon's decisions set it (route.StatusChange), a new row starting in
// the backlog. It is the backfill of nextgen Gordon M1.1.
package tasksync

import (
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// Labels the derivation reads that no routing policy field names: the
// flags' labels, which a set-flag command writes, and the label the
// cluster triage agent files its tasks with.
const (
	LocalLabel         = route.LocalLabel
	ManualStepsLabel   = route.ManualStepsLabel
	ClusterTriageLabel = "cluster-triage"
)

// Derive is the task row and relations of t, a task of proj. Its
// auto-merge flag is the auto-merge label as its trusted creator made it
// (what route's merge when green and readiness read), off while either is
// unset. Status is
// left empty: Gordon's own decisions set it (route.StatusChange), so a
// new row starts in the backlog and an existing one keeps its own. Effort
// is left empty too: Vikunja has no per-task effort, so a new task takes
// its project's default and an existing one keeps its own
// (store.SyncTasks). The description is Vikunja's HTML without the NUL
// characters PostgreSQL text refuses, which fills the row's only while it
// has none (store.SyncTasks); nil for an empty one, so a description
// written in Vikunja later still fills the row.
func Derive(cfg profile.Config, proj profile.Project, t event.Task) (store.TaskRow, []store.TaskRelation) {
	row := store.TaskRow{
		VikunjaID: t.ID, Project: proj.Name, Title: t.Title,
		Mode: store.ModeOf(route.Router{Config: cfg}.TaskMode(proj, t)), Agent: Agent(cfg, t),
		Local: t.HasLabel(LocalLabel), ManualSteps: t.HasLabel(ManualStepsLabel), Origin: Origin(t),
		AutoMerge:   t.LabelBy(cfg.Policy.AutoMergeLabel, cfg.Policy.AutoMergeLabelCreator),
		Description: store.FillDescription(strings.ReplaceAll(t.Description, "\x00", "")),
	}
	return row, Relations(t)
}

// Origin is what filed t: OriginClusterTriage for a task with the
// cluster triage label, OriginNone otherwise.
func Origin(t event.Task) store.TaskOrigin {
	if t.HasLabel(ClusterTriageLabel) {
		return store.OriginClusterTriage
	}
	return store.OriginNone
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
