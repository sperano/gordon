package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// GordonOnlyTasks reads and writes the tasks (store.Store): every
// lifecycle write goes to a task's row, its labels and its relations.
type GordonOnlyTasks interface {
	GordonTaskByKey(ctx context.Context, key int64) (store.GordonTask, bool, error)
	SetTaskLabel(ctx context.Context, key int64, title, createdBy string, on, trusted bool) error
	SyncGordonAutoMerge(ctx context.Context, key int64, title, creator string) error
	SetKeyedRelation(ctx context.Context, key int64, kind string, other int64, remove bool) (bool, error)
	HasKeyedRelation(ctx context.Context, key int64, kind string, other int64) (bool, error)
	SetGordonAgent(ctx context.Context, key int64, agent string) error
	CloseGordonTask(ctx context.Context, key int64) error
	CreateGordonTask(ctx context.Context, t store.NewGordonTask) (int64, bool, error)
	GordonTaskByCreateKey(ctx context.Context, createKey string) (int64, bool, error)
}

// errNoGordonTasks is a write on an executor without Gordon's task
// store.
var errNoGordonTasks = errors.New("no task store")

// relationKinds maps a stored relation's kind, from the read task's side,
// to Vikunja's relation kind (Task.RelatedTasks).
var relationKinds = map[store.RelatedKind]string{
	store.RelatedParent: store.VikunjaParentTask, store.RelatedSubtask: store.VikunjaSubtask,
	store.RelatedBlockedBy: store.VikunjaBlocked, store.RelatedBlocking: store.VikunjaBlocking,
	store.RelatedRelated: store.VikunjaRelated,
}

// task reads the task keyed id as the lifecycle writes it
// (gordonTask). A key naming no task fails for good: no retry finds it.
func (e *Executor) task(ctx context.Context, id int64) (Task, error) {
	if err := e.requireGordon(); err != nil {
		return Task{}, err
	}
	g, ok, err := e.Gordon.GordonTaskByKey(ctx, id)
	switch {
	case err != nil:
		return Task{}, err
	case !ok:
		return Task{}, worker.Permanent(fmt.Errorf("task key %d: %w", id, store.ErrNoTask))
	}
	return e.gordonTask(g), nil
}

// gordonTask is the task g as the lifecycle reads it: its task key as
// its id, its labels by title, its agent as its one assignee, no bucket,
// its creator (Gordon's service user when Gordon created it on its own,
// a task imported from Vikunja's creator there).
func (e *Executor) gordonTask(g store.GordonTask) Task {
	t := Task{ID: g.Row.Key, ProjectID: e.projectID(g.Row.Project), Title: g.Row.Title, Description: g.Description,
		Index: g.ID, Done: g.Done(), Labels: []Label{}, Assignees: []User{},
		CreatedBy: User{Username: g.Creator}}
	if g.CreatedByGordon() {
		t.CreatedBy = User{Username: e.Policy.VikunjaServiceUser}
	}
	for _, l := range g.Labels {
		t.Labels = append(t.Labels, Label{Title: l.Title, CreatedBy: User{Username: l.CreatedBy}})
	}
	if g.Row.Agent != "" {
		t.Assignees = append(t.Assignees, User{Username: g.Row.Agent})
	}
	addRelated(&t, g.Relations)
	return t
}

// projectID is the Vikunja id of the configured project named name, 0
// when none is.
func (e *Executor) projectID(name string) int64 {
	i := slices.IndexFunc(e.Projects, func(p ProjectRef) bool { return p.Name == name })
	if i < 0 {
		return 0
	}
	return e.Projects[i].VikunjaID
}

// ProjectRef is a configured project's name, Vikunja id and the agent
// its new tasks are assigned to ("" for none: profile.Project's
// AutoAssignVariant).
type ProjectRef struct {
	Name              string
	VikunjaID         int64
	AutoAssignVariant string
}

// autoAssignVariant is the agent the configured project of Vikunja id
// project assigns its new tasks to, "" for none.
func (e *Executor) autoAssignVariant(project int64) string {
	i := slices.IndexFunc(e.Projects, func(p ProjectRef) bool { return p.VikunjaID == project })
	if i < 0 {
		return ""
	}
	return e.Projects[i].AutoAssignVariant
}

// addRelated adds rels to t's related tasks, each once per kind.
func addRelated(t *Task, rels []store.KeyedRelated) {
	for _, r := range rels {
		kind, ok := relationKinds[r.Kind]
		if !ok || slices.ContainsFunc(t.RelatedTasks[kind], func(o Related) bool { return o.ID == r.Key }) {
			continue
		}
		if t.RelatedTasks == nil {
			t.RelatedTasks = map[string][]Related{}
		}
		t.RelatedTasks[kind] = append(t.RelatedTasks[kind], Related{ID: r.Key, Title: r.Title, Index: r.GordonID,
			Done: r.Done})
	}
}

// putLabel puts the label titled title on the task id, as
// created by creator ("": Gordon's service user), or takes it off; a
// label put on as the trusted auto-merge creator becomes that creator's
// even when the task carries an untrusted one of its title. A write of
// the auto-merge label also sets the row's auto-merge flag to whether
// the task carries it as its trusted creator made it.
func (e *Executor) putLabel(ctx context.Context, id int64, title, creator string, on bool) error {
	trusted := creator != "" && creator == e.Policy.AutoMergeLabelCreator
	if creator == "" {
		creator = e.Policy.VikunjaServiceUser
	}
	if err := e.Gordon.SetTaskLabel(ctx, id, title, creator, on, trusted); err != nil {
		return err
	}
	return e.syncAutoMerge(ctx, id, title)
}

// isAutoMerge reports title the configured auto-merge label.
func (e *Executor) isAutoMerge(title string) bool {
	return e.Policy.AutoMergeLabel != "" && title == e.Policy.AutoMergeLabel
}

// syncAutoMerge sets the task id's auto-merge flag to whether
// it carries the auto-merge label as its trusted creator made it, when
// title is that label.
func (e *Executor) syncAutoMerge(ctx context.Context, id int64, title string) error {
	if !e.isAutoMerge(title) {
		return nil
	}
	return e.Gordon.SyncGordonAutoMerge(ctx, id, title, e.Policy.AutoMergeLabelCreator)
}

// autoMergeSynced reports the auto-merge flag of task id as syncAutoMerge
// leaves it, so a write of the auto-merge label whose flag sync failed is
// not applied yet and its retry syncs the flag. Always true for any other
// label.
func (e *Executor) autoMergeSynced(ctx context.Context, id int64, title string) (bool, error) {
	if e.Gordon == nil || !e.isAutoMerge(title) {
		return true, nil
	}
	g, ok, err := e.Gordon.GordonTaskByKey(ctx, id)
	if err != nil || !ok {
		return err == nil, err
	}
	creator := e.Policy.AutoMergeLabelCreator
	want := slices.ContainsFunc(g.Labels, func(l store.TaskLabel) bool { return l.Title == title && l.CreatedBy == creator })
	return g.Row.AutoMerge == want, nil
}

// requireGordon fails a write that needs Gordon's task store for good
// when the executor has none.
func (e *Executor) requireGordon() error {
	if e.Gordon == nil {
		return worker.Permanent(errNoGordonTasks)
	}
	return nil
}

// announcedKinds are the writes whose task's update decision does what
// follows the write (a done task's requeues of the tasks it blocked, its
// parent's chain): with no Vikunja webhook naming the task, the executor
// queues that update itself (announce).
var announcedKinds = map[action.Kind]bool{action.AddLabel: true, action.RemoveLabel: true, action.SyncLabel: true,
	action.Assign: true, action.AssignIfUnassigned: true, action.MarkDone: true, action.SetRelation: true,
	action.SetAgent: true, action.MoveTask: true}

// errNoAnnounceQueue is a write with no inbox to queue its task's update
// in.
var errNoAnnounceQueue = errors.New("no queue for a task's update")

// updates are the synthetic task.updated deliveries a's write stands
// for: one per task it changed (a relation changes both of its tasks),
// named for the action, so each is queued once. A write on no task has
// none.
func (e *Executor) updates(ctx context.Context, a action.Action) ([]store.Delivery, error) {
	if e.Gordon == nil || !announcedKinds[a.Kind] {
		return nil, nil
	}
	ids := []int64{mustTask(a)}
	if a.Kind == action.SetRelation {
		r, err := relationOf(a)
		if err != nil {
			return nil, err
		}
		ids = append(ids, r.other)
	}
	var out []store.Delivery
	for _, id := range ids {
		g, ok, err := e.Gordon.GordonTaskByKey(ctx, id)
		if err != nil || !ok {
			if err != nil {
				return nil, err
			}
			continue
		}
		d, err := store.TaskUpdate(id, e.projectID(g.Row.Project), event.Synthetic{Requeue: a.Key})
		if err != nil {
			return nil, worker.Permanent(err)
		}
		out = append(out, d)
	}
	return out, nil
}

// announced reports every update a's write stands for queued.
func (e *Executor) announced(ctx context.Context, a action.Action) (bool, error) {
	ds, err := e.updates(ctx, a)
	if err != nil || len(ds) == 0 {
		return err == nil, err
	}
	if e.Starts == nil {
		return false, worker.Permanent(errNoAnnounceQueue)
	}
	for _, d := range ds {
		if queued, err := e.Starts.Queued(ctx, d.DeliveryKey); err != nil || !queued {
			return false, err
		}
	}
	return true, nil
}

// announce queues the updates a's write stands for, each unless it is
// queued already.
func (e *Executor) announce(ctx context.Context, a action.Action) error {
	ds, err := e.updates(ctx, a)
	if err != nil || len(ds) == 0 {
		return err
	}
	if e.Starts == nil {
		return worker.Permanent(errNoAnnounceQueue)
	}
	_, err = e.Starts.Enqueue(ctx, ds)
	return err
}
