package worker

import (
	"context"
	"fmt"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// GordonTasks reads a task by its Gordon id (store.Store).
type GordonTasks interface {
	GordonTaskByKey(ctx context.Context, key int64) (store.GordonTask, bool, error)
}

// KeyedTasks reads a task by its Gordon id (store.TaskRow.Key), as the
// router reads one: from its row, labels and relations.
type KeyedTasks struct {
	Config profile.Config
	Gordon GordonTasks
}

// taskProvider names Gordon's own task rows in a failed read's error.
const taskProvider = "gordon"

// Task reads the task keyed key; a key naming no task is a not-found
// read (upstream.NotFound), as a task that no longer exists was: the
// router decides without it rather than retrying.
func (k KeyedTasks) Task(ctx context.Context, key int64) (event.Task, error) {
	g, ok, err := k.Gordon.GordonTaskByKey(ctx, key)
	switch {
	case err != nil:
		return event.Task{}, err
	case !ok:
		return event.Task{}, &upstream.Error{Provider: taskProvider, Class: upstream.NotFound,
			Err: fmt.Errorf("task key %d: %w", key, store.ErrNoTask)}
	}
	return k.gordonTask(g), nil
}

// gordonTask is the task g as a fresh read shows a task: its Gordon id
// as its id, its project's id from the configuration (0 for a
// project Gordon does not route), its labels as their creators made
// them, its agent as its one assignee, its origin, its mode and ops
// target, its account choice, its creator (Gordon's service user when Gordon created it
// on its own: store.GordonTask.CreatedByGordon; a task imported from
// Vikunja, the creator it had there; none otherwise, which no owner check accepts),
// and its Gordon id as its index.
func (k KeyedTasks) gordonTask(g store.GordonTask) event.Task {
	t := event.Task{ID: g.Row.Key, GordonID: g.ID, GordonOnly: true, ProjectID: k.projectID(g.Row.Project),
		Title: g.Row.Title, Description: g.Description, Done: g.Done(), Labels: []string{}, Assignees: []string{},
		Index: g.ID, CreatedBy: g.Creator, Origin: string(g.Row.Origin), Mode: string(g.Row.Mode),
		OpsTarget: g.Row.OpsTarget, Account: g.Row.Account}
	if g.CreatedByGordon() {
		t.CreatedBy = k.Config.Policy.ServiceUser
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

// projectID is the id of the configured project named name, 0
// when none is.
func (k KeyedTasks) projectID(name string) int64 {
	p, _ := k.Config.ProjectNamed(name)
	return p.ID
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
