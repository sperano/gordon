package worker

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// GordonTasks reads the Gordon-only tasks, which only Gordon holds, and
// the relations of any task to them (store.Store).
type GordonTasks interface {
	GordonTaskByKey(ctx context.Context, key int64) (store.GordonTask, bool, error)
	GordonRelationsOf(ctx context.Context, key int64) ([]store.KeyedRelated, error)
}

// KeyedTasks reads a task by its task key (store.TaskRow.Key), as the
// router reads one: a Gordon-only task from its row, labels and
// relations; any other from Vikunja, with its relations to Gordon-only
// tasks added (Vikunja cannot list them). A Gordon-only task is never
// read from Vikunja, which has no task of that id.
type KeyedTasks struct {
	Config  profile.Config
	Vikunja TaskReader
	Gordon  GordonTasks
}

// Task reads the task keyed key.
func (k KeyedTasks) Task(ctx context.Context, key int64) (event.Task, error) {
	g, ok, err := k.Gordon.GordonTaskByKey(ctx, key)
	switch {
	case err != nil:
		return event.Task{}, err
	case ok:
		return k.gordonTask(g), nil
	}
	t, err := k.Vikunja.Task(ctx, key)
	if err != nil {
		return event.Task{}, err
	}
	rels, err := k.Gordon.GordonRelationsOf(ctx, key)
	if err != nil {
		return event.Task{}, err
	}
	k.addRelations(&t.Relations, rels)
	return t, nil
}

// gordonTask is the Gordon-only task g as a fresh read shows a task: its
// project's Vikunja id from the configuration (0 for a project Gordon
// does not route), its labels as their creators made them, its agent
// as its one assignee, no Kanban bucket (Gordon's status is its card),
// Gordon's service user as its creator when Gordon created it on its own
// (store.GordonTask.CreatedByGordon; no creator otherwise, which no
// owner check accepts), and its Gordon id as its index.
func (k KeyedTasks) gordonTask(g store.GordonTask) event.Task {
	t := event.Task{ID: g.ID, GordonID: g.ID, GordonOnly: true, ProjectID: k.projectID(g.Row.Project), Title: g.Row.Title,
		Description: g.Description, Done: g.Done(), Labels: []string{}, Assignees: []string{}, Buckets: []string{},
		Index: g.ID}
	if g.CreatedByGordon() {
		t.CreatedBy = k.Config.Policy.VikunjaServiceUser
	}
	for _, l := range g.Labels {
		t.Labels = append(t.Labels, l.Title)
		if l.CreatedBy != "" {
			if t.LabelCreators == nil {
				t.LabelCreators = map[string][]string{}
			}
			t.LabelCreators[l.Title] = append(t.LabelCreators[l.Title], l.CreatedBy)
		}
	}
	if g.Row.Agent != "" {
		t.Assignees = append(t.Assignees, g.Row.Agent)
	}
	k.addRelations(&t.Relations, g.Relations)
	return t
}

// projectID is the Vikunja id of the configured project named name, 0
// when none is.
func (k KeyedTasks) projectID(name string) int64 {
	p, _ := k.Config.ProjectNamed(name)
	return p.VikunjaID
}

// addRelations adds rels to the lists of their kinds, each related task
// once per kind.
func (k KeyedTasks) addRelations(to *event.Relations, rels []store.KeyedRelated) {
	for _, r := range rels {
		list := relatedList(to, r.Kind)
		if list == nil || slices.ContainsFunc(*list, func(o event.Related) bool { return o.ID == r.Key }) {
			continue
		}
		*list = append(*list, event.Related{ID: r.Key, ProjectID: k.projectID(r.Project), Title: r.Title,
			Index: r.GordonID, Done: r.Done})
	}
}

// relatedList is the list of to that holds the related kind, nil for an
// unknown kind.
func relatedList(to *event.Relations, kind store.RelatedKind) *[]event.Related {
	switch kind {
	case store.RelatedParent:
		return &to.Parents
	case store.RelatedSubtask:
		return &to.Subtasks
	case store.RelatedBlockedBy:
		return &to.BlockedBy
	case store.RelatedBlocking:
		return &to.Blocking
	case store.RelatedRelated:
		return &to.Related
	}
	return nil
}
