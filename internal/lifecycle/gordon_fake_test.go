package lifecycle

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// firstGordonID is the Gordon id of the fake's first task Gordon
// creates; the tasks a test puts keep the ids it names.
const firstGordonID = 5000

// gordonTask is a task of the fake.
type gordonTask struct {
	createKey string
	row       store.TaskRow
	desc      string
	labels    []store.TaskLabel
}

// imported is what the fake knows of a task imported from Vikunja: its
// Vikunja creator.
type imported struct {
	creator string
}

// gordonEdge is a relation as task_relations stores it, by Gordon id.
type gordonEdge struct {
	from int64
	kind store.RelationKind
	to   int64
}

// fakeGordon is Gordon's store of tasks in memory, with the store's
// semantics: one task per create key, labels by title, a flag's label
// setting its flag, relations stored in one direction by Gordon id, a
// close reading the won't-do label, and ErrNoTask for an id naming no
// task. imported are the tasks imported from Vikunja, by Gordon id.
type fakeGordon struct {
	mu       sync.Mutex
	next     int64
	tasks    map[int64]*gordonTask
	imported map[int64]imported
	edges    []gordonEdge
	// writes are the writes made, in order.
	writes []string
	// fail fails every call; failCreate the creates only, failSync the
	// auto-merge syncs only; failRead the reads of these Gordon ids.
	fail, failCreate, failSync error
	failRead                   map[int64]error
	// superseded reports every set-agent and move-task superseded;
	// target and key are those of the last one's lock.
	superseded  bool
	target, key string
	// live are the live runs of each task (LiveTaskRuns);
	// failLive fails their read.
	live     map[int64][]string
	failLive error
}

func newGordon() *fakeGordon {
	return &fakeGordon{next: firstGordonID, tasks: map[int64]*gordonTask{},
		imported: map[int64]imported{}, failRead: map[int64]error{}}
}

func (g *fakeGordon) lock() func() {
	g.mu.Lock()
	return g.mu.Unlock
}

// add puts a task Gordon created in the fake and returns its id.
func (g *fakeGordon) add(t gordonTask) int64 {
	defer g.lock()()
	return g.insert(t)
}

func (g *fakeGordon) insert(t gordonTask) int64 {
	id := g.next
	g.next++
	defaults(&t)
	t.row.ID = id
	g.tasks[id] = &t
	return id
}

func defaults(t *gordonTask) {
	if t.row.Status == "" {
		t.row.Status = store.StatusBacklog
	}
	if t.row.Mode == "" {
		t.row.Mode = store.ModeDo
	}
}

// addImported puts the task imported from Vikunja as Gordon id id,
// created there by creator, in the fake, or replaces it (its relations
// kept).
func (g *fakeGordon) addImported(id int64, creator string, t gordonTask) {
	defer g.lock()()
	defaults(&t)
	t.row.ID = id
	g.tasks[id] = &t
	g.imported[id] = imported{creator: creator}
}

// get is task id, a copy.
func (g *fakeGordon) get(id int64) gordonTask {
	defer g.lock()()
	t := *g.tasks[id]
	t.labels = slices.Clone(t.labels)
	return t
}

// ids are the ids of the tasks Gordon created, ascending.
func (g *fakeGordon) ids() []int64 {
	defer g.lock()()
	var out []int64
	for id := range g.tasks {
		if _, ok := g.imported[id]; !ok {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

func (g *fakeGordon) exists(id int64) bool {
	_, ok := g.tasks[id]
	return ok
}

// noTask is the store's error for an id naming no task.
func noTask(id int64) error { return fmt.Errorf("task %d: %w", id, store.ErrNoTask) }

func (g *fakeGordon) GordonTaskByID(_ context.Context, id int64) (store.GordonTask, bool, error) {
	defer g.lock()()
	if err := cmp.Or(g.fail, g.failRead[id]); err != nil {
		return store.GordonTask{}, false, err
	}
	t, ok := g.tasks[id]
	if !ok {
		return store.GordonTask{}, false, nil
	}
	return store.GordonTask{ID: id, Row: t.row, Description: t.desc, CreatedKey: t.createKey,
		Creator: g.imported[id].creator, Labels: slices.Clone(t.labels), Relations: g.related(id)}, true, nil
}

// related are the tasks related to id, both sides, by kind then Gordon
// id.
func (g *fakeGordon) related(id int64) []store.RelatedRef {
	var out []store.RelatedRef
	add := func(kind store.RelatedKind, other int64) {
		t := g.tasks[other]
		out = append(out, store.RelatedRef{Kind: kind, ID: other,
			Project: t.row.Project, Title: t.row.Title,
			Done: t.row.Status == store.StatusDone || t.row.Status == store.StatusWontDo})
	}
	for _, e := range g.edges {
		switch {
		case e.from == id:
			add(map[store.RelationKind]store.RelatedKind{store.RelationParent: store.RelatedParent,
				store.RelationBlockedBy: store.RelatedBlockedBy, store.RelationRelated: store.RelatedRelated}[e.kind], e.to)
		case e.to == id:
			add(map[store.RelationKind]store.RelatedKind{store.RelationParent: store.RelatedSubtask,
				store.RelationBlockedBy: store.RelatedBlocking, store.RelationRelated: store.RelatedRelated}[e.kind], e.from)
		}
	}
	slices.SortFunc(out, func(a, b store.RelatedRef) int {
		return cmp.Or(strings.Compare(string(a.Kind), string(b.Kind)), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func (g *fakeGordon) SetTaskLabel(_ context.Context, key int64, title, createdBy string, on, trusted bool) error {
	defer g.lock()()
	t, ok := g.tasks[key]
	switch {
	case g.fail != nil:
		return g.fail
	case !ok:
		return noTask(key)
	}
	has := slices.ContainsFunc(t.labels, func(l store.TaskLabel) bool { return l.Title == title })
	switch {
	case on && !has:
		t.labels = append(t.labels, store.TaskLabel{Title: title, CreatedBy: createdBy})
		slices.SortFunc(t.labels, func(a, b store.TaskLabel) int { return strings.Compare(a.Title, b.Title) })
	case on && trusted:
		t.labels[slices.IndexFunc(t.labels, func(l store.TaskLabel) bool { return l.Title == title })].CreatedBy = createdBy
	case !on:
		t.labels = slices.DeleteFunc(t.labels, func(l store.TaskLabel) bool { return l.Title == title })
	}
	switch title {
	case route.LocalLabel:
		t.row.Local = on
	case route.ManualStepsLabel:
		t.row.ManualSteps = on
	}
	g.writes = append(g.writes, fmt.Sprintf("label %d %s %v by %s", key, title, on, createdBy))
	return nil
}

func (g *fakeGordon) SyncGordonAutoMerge(_ context.Context, key int64, title, creator string) error {
	defer g.lock()()
	t, ok := g.tasks[key]
	switch {
	case g.fail != nil:
		return g.fail
	case g.failSync != nil:
		return g.failSync
	case !ok:
		return noTask(key)
	}
	t.row.AutoMerge = slices.ContainsFunc(t.labels, func(l store.TaskLabel) bool {
		return l.Title == title && l.CreatedBy == creator
	})
	return nil
}

// fakeEdge is storedEdge's fold of a Vikunja relation kind.
func fakeEdge(key int64, kind string, other int64) (gordonEdge, error) {
	switch kind {
	case store.RelationActionParentTask:
		return gordonEdge{key, store.RelationParent, other}, nil
	case store.RelationActionSubtask:
		return gordonEdge{other, store.RelationParent, key}, nil
	case store.RelationActionBlocked:
		return gordonEdge{key, store.RelationBlockedBy, other}, nil
	case store.RelationActionBlocking:
		return gordonEdge{other, store.RelationBlockedBy, key}, nil
	case store.RelationActionRelated:
		return gordonEdge{min(key, other), store.RelationRelated, max(key, other)}, nil
	}
	return gordonEdge{}, fmt.Errorf("relation kind %q", kind)
}

func (g *fakeGordon) SetTaskRelation(_ context.Context, key int64, kind string, other int64, remove bool) (bool, error) {
	defer g.lock()()
	if g.fail != nil {
		return false, g.fail
	}
	return g.setEdge(key, kind, other, remove)
}

func (g *fakeGordon) setEdge(key int64, kind string, other int64, remove bool) (bool, error) {
	e, err := fakeEdge(key, kind, other)
	switch {
	case err != nil:
		return false, err
	case !g.exists(e.from):
		return false, noTask(e.from)
	case !g.exists(e.to):
		return false, noTask(e.to)
	}
	i := slices.Index(g.edges, e)
	switch {
	case remove && i >= 0:
		g.edges = slices.Delete(g.edges, i, i+1)
	case !remove && i < 0:
		g.edges = append(g.edges, e)
	default:
		return false, nil
	}
	g.writes = append(g.writes, fmt.Sprintf("relation %d %s %d remove=%v", key, kind, other, remove))
	return true, nil
}

func (g *fakeGordon) HasTaskRelation(_ context.Context, key int64, kind string, other int64) (bool, error) {
	defer g.lock()()
	e, err := fakeEdge(key, kind, other)
	if err != nil || g.fail != nil {
		return false, errors.Join(err, g.fail)
	}
	return slices.Contains(g.edges, e), nil
}

func (g *fakeGordon) SetGordonAgent(_ context.Context, key int64, agent string) error {
	defer g.lock()()
	t, ok := g.tasks[key]
	switch {
	case g.fail != nil:
		return g.fail
	case !ok:
		return noTask(key)
	}
	t.row.Agent = agent
	g.writes = append(g.writes, fmt.Sprintf("agent %d %s", key, agent))
	return nil
}

func (g *fakeGordon) CloseGordonTask(_ context.Context, key int64) error {
	defer g.lock()()
	t, ok := g.tasks[key]
	switch {
	case g.fail != nil:
		return g.fail
	case !ok:
		return noTask(key)
	case t.row.Status == store.StatusDone || t.row.Status == store.StatusWontDo:
		return nil
	}
	t.row.Status = store.StatusDone
	if slices.ContainsFunc(t.labels, func(l store.TaskLabel) bool { return l.Title == route.WontDoLabel }) {
		t.row.Status = store.StatusWontDo
	}
	g.writes = append(g.writes, fmt.Sprintf("close %d %s", key, t.row.Status))
	return nil
}

func (g *fakeGordon) CreateGordonTask(_ context.Context, nt store.NewGordonTask) (int64, bool, error) {
	defer g.lock()()
	switch {
	case g.fail != nil || g.failCreate != nil:
		return 0, false, errors.Join(g.fail, g.failCreate)
	case strings.TrimSpace(nt.CreateKey) == "":
		return 0, false, store.ErrNoCreateKey
	}
	for id, t := range g.tasks {
		if t.createKey == nt.CreateKey {
			return id, false, nil
		}
	}
	for _, r := range nt.Relations {
		if !g.exists(r.Other) {
			return 0, false, noTask(r.Other)
		}
	}
	t := gordonTask{createKey: nt.CreateKey, row: nt.Row, labels: slices.Clone(nt.Labels)}
	if nt.Row.Description != nil {
		t.desc = *nt.Row.Description
	}
	t.row.Description = nil
	id := g.insert(t)
	for _, r := range nt.Relations {
		if _, err := g.setEdge(id, r.Kind, r.Other, false); err != nil {
			return 0, false, err
		}
	}
	g.writes = append(g.writes, "create "+nt.CreateKey)
	return id, true, nil
}

func (g *fakeGordon) GordonTaskByCreateKey(_ context.Context, createKey string) (int64, bool, error) {
	defer g.lock()()
	for id, t := range g.tasks {
		if t.createKey == createKey {
			return id, true, g.fail
		}
	}
	return 0, false, g.fail
}

func (g *fakeGordon) PushRuleTasks(_ context.Context, project, markPrefix string, closed bool,
	limit int) ([]store.RuleTask, error) {
	defer g.lock()()
	if g.fail != nil {
		return nil, g.fail
	}
	var out []store.RuleTask
	for key, t := range g.tasks {
		_, legacy := g.imported[key]
		isClosed := t.row.Status == store.StatusDone || t.row.Status == store.StatusWontDo
		if t.row.Project == project && strings.Contains(t.desc, markPrefix) && isClosed == closed &&
			(legacy || strings.HasPrefix(t.createKey, store.CreatePushTask+":")) {
			out = append(out, store.RuleTask{Key: key, Description: t.desc, Legacy: legacy})
		}
	}
	newestFirst(out, func(r store.RuleTask) int64 { return r.Key })
	return out[:min(len(out), limit)], nil
}

// newestFirst sorts items by their task's Gordon id, highest first, as
// the store does.
func newestFirst[T any](items []T, key func(T) int64) {
	slices.SortFunc(items, func(x, y T) int { return cmp.Compare(key(y), key(x)) })
}

func (g *fakeGordon) MarkedTasks(_ context.Context, createKey, project, mark string,
	match func(string) bool) (bool, []int64, error) {
	defer g.lock()()
	if g.fail != nil {
		return false, nil, g.fail
	}
	for _, t := range g.tasks {
		if t.createKey == createKey {
			return true, nil, nil
		}
	}
	var legacy []int64
	for key := range g.imported {
		t := g.tasks[key]
		if t.row.Project == project && strings.Contains(t.desc, mark) && match(t.desc) {
			legacy = append(legacy, key)
		}
	}
	newestFirst(legacy, func(k int64) int64 { return k })
	return false, legacy, nil
}

// TaskByID reads the row of task id, store.ErrNoTask for none.
func (g *fakeGordon) TaskByID(_ context.Context, id int64) (store.TaskRow, error) {
	defer g.lock()()
	if g.fail != nil {
		return store.TaskRow{}, g.fail
	}
	if t, ok := g.tasks[id]; ok {
		return t.row, nil
	}
	return store.TaskRow{}, store.ErrNoTask
}

func (g *fakeGordon) WithTaskStatus(ctx context.Context, _ string, key int64,
	fn func(context.Context, store.TaskStatus) error) error {
	row, err := g.TaskByID(ctx, key)
	if errors.Is(err, store.ErrNoTask) {
		return fn(ctx, "")
	}
	if err != nil {
		return err
	}
	return fn(ctx, row.Status)
}

// setStatus sets a task's status, as a decision does.
func (g *fakeGordon) setStatus(id int64, s store.TaskStatus) {
	defer g.lock()()
	g.tasks[id].row.Status = s
}
