package lifecycle

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// firstGordonID is the Gordon id of the fake's first Gordon-only task:
// above the fake Vikunja's ids, as Gordon-only ids are above Vikunja's
// (the migration's floor).
const firstGordonID = 5000

// gordonTask is a Gordon-only task of the fake.
type gordonTask struct {
	createKey string
	row       store.TaskRow
	desc      string
	labels    []store.TaskLabel
}

// gordonEdge is a relation as task_relations stores it, by task key.
type gordonEdge struct {
	from int64
	kind store.RelationKind
	to   int64
}

// legacyTask is a task Vikunja holds that the fake's rows know of: its
// project, description and whether it is closed.
type legacyTask struct {
	project, desc string
	closed        bool
}

// fakeGordon is Gordon's store of Gordon-only tasks in memory, with the
// store's semantics: one task per create key, labels by title, a flag's
// label setting its flag, relations stored in one direction by key, a
// close reading the won't-do label. vikunja are the tasks Vikunja holds
// that have a row (a relation may name them), with their row status.
type fakeGordon struct {
	mu      sync.Mutex
	next    int64
	tasks   map[int64]*gordonTask
	edges   []gordonEdge
	vikunja map[int64]store.TaskStatus
	legacy  map[int64]legacyTask
	// writes are the writes made, in order.
	writes []string
	// fail fails every call; failCreate the creates only, failSync the
	// auto-merge syncs only.
	fail, failCreate, failSync error
}

func newGordon() *fakeGordon {
	return &fakeGordon{next: firstGordonID, tasks: map[int64]*gordonTask{}, vikunja: map[int64]store.TaskStatus{},
		legacy: map[int64]legacyTask{}}
}

// withGordon is ex reading and writing g's Gordon-only tasks and rows,
// project 3 configured as gordon (auto-assigning claude-opus), and its
// updates queued in starts.
func withGordon(ex *Executor, g *fakeGordon, starts Starts) *Executor {
	ex.Gordon, ex.Tasks, ex.PushRows, ex.MajorRows, ex.Starts = g, g, g, g, starts
	ex.Projects = []ProjectRef{{Name: "gordon", VikunjaID: 3, AutoAssignVariant: "claude-opus"}}
	return ex
}

func (g *fakeGordon) lock() func() {
	g.mu.Lock()
	return g.mu.Unlock
}

// add puts a Gordon-only task in the fake and returns its id.
func (g *fakeGordon) add(t gordonTask) int64 {
	defer g.lock()()
	return g.insert(t)
}

func (g *fakeGordon) insert(t gordonTask) int64 {
	id := g.next
	g.next++
	if t.row.Status == "" {
		t.row.Status = store.StatusBacklog
	}
	if t.row.Mode == "" {
		t.row.Mode = store.ModeDo
	}
	t.row.Key = id
	g.tasks[id] = &t
	return id
}

// get is Gordon-only task id, a copy.
func (g *fakeGordon) get(id int64) gordonTask {
	defer g.lock()()
	t := *g.tasks[id]
	t.labels = slices.Clone(t.labels)
	return t
}

// ids are the Gordon-only tasks' ids, ascending.
func (g *fakeGordon) ids() []int64 {
	defer g.lock()()
	var out []int64
	for id := range g.tasks {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func (g *fakeGordon) exists(key int64) bool {
	_, gordon := g.tasks[key]
	_, vikunja := g.vikunja[key]
	return gordon || vikunja
}

func (g *fakeGordon) IsGordonOnly(_ context.Context, key int64) (bool, error) {
	defer g.lock()()
	_, ok := g.tasks[key]
	return ok, g.fail
}

func (g *fakeGordon) GordonTaskByKey(_ context.Context, key int64) (store.GordonTask, bool, error) {
	defer g.lock()()
	if g.fail != nil {
		return store.GordonTask{}, false, g.fail
	}
	t, ok := g.tasks[key]
	if !ok {
		return store.GordonTask{}, false, nil
	}
	return store.GordonTask{ID: key, Row: t.row, Description: t.desc, CreatedKey: t.createKey,
		Labels: slices.Clone(t.labels), Relations: g.related(key, false)}, true, nil
}

func (g *fakeGordon) GordonRelationsOf(_ context.Context, key int64) ([]store.KeyedRelated, error) {
	defer g.lock()()
	return g.related(key, true), g.fail
}

// related are the tasks related to key, both sides, by kind then id;
// with gordonOnly only the Gordon-only ones.
func (g *fakeGordon) related(key int64, gordonOnly bool) []store.KeyedRelated {
	var out []store.KeyedRelated
	add := func(kind store.RelatedKind, other int64) {
		t, isGordon := g.tasks[other]
		if gordonOnly && !isGordon {
			return
		}
		r := store.KeyedRelated{Kind: kind, Key: other, GordonID: other}
		if isGordon {
			r.Project, r.Title = t.row.Project, t.row.Title
			r.Done = t.row.Status == store.StatusDone || t.row.Status == store.StatusWontDo
		}
		out = append(out, r)
	}
	for _, e := range g.edges {
		switch {
		case e.from == key:
			add(map[store.RelationKind]store.RelatedKind{store.RelationParent: store.RelatedParent,
				store.RelationBlockedBy: store.RelatedBlockedBy, store.RelationRelated: store.RelatedRelated}[e.kind], e.to)
		case e.to == key:
			add(map[store.RelationKind]store.RelatedKind{store.RelationParent: store.RelatedSubtask,
				store.RelationBlockedBy: store.RelatedBlocking, store.RelationRelated: store.RelatedRelated}[e.kind], e.from)
		}
	}
	slices.SortFunc(out, func(a, b store.KeyedRelated) int {
		if a.Kind != b.Kind {
			return strings.Compare(string(a.Kind), string(b.Kind))
		}
		return int(a.Key - b.Key)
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
		return store.ErrNotGordonOnly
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
		return store.ErrNotGordonOnly
	}
	t.row.AutoMerge = slices.ContainsFunc(t.labels, func(l store.TaskLabel) bool {
		return l.Title == title && l.CreatedBy == creator
	})
	return nil
}

// fakeEdge is storedEdge's fold of a Vikunja relation kind.
func fakeEdge(key int64, kind string, other int64) (gordonEdge, error) {
	switch kind {
	case store.VikunjaParentTask:
		return gordonEdge{key, store.RelationParent, other}, nil
	case store.VikunjaSubtask:
		return gordonEdge{other, store.RelationParent, key}, nil
	case store.VikunjaBlocked:
		return gordonEdge{key, store.RelationBlockedBy, other}, nil
	case store.VikunjaBlocking:
		return gordonEdge{other, store.RelationBlockedBy, key}, nil
	case store.VikunjaRelated:
		return gordonEdge{min(key, other), store.RelationRelated, max(key, other)}, nil
	}
	return gordonEdge{}, fmt.Errorf("relation kind %q", kind)
}

func (g *fakeGordon) SetKeyedRelation(_ context.Context, key int64, kind string, other int64, remove bool) (bool, error) {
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
	case !g.exists(e.from) || !g.exists(e.to):
		return false, store.ErrNoTask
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

func (g *fakeGordon) HasKeyedRelation(_ context.Context, key int64, kind string, other int64) (bool, error) {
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
		return store.ErrNotGordonOnly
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
		return store.ErrNotGordonOnly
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
			return 0, false, store.ErrNoTask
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
	consider := func(key int64, proj, d string, isClosed, legacy bool) {
		if proj == project && strings.Contains(d, markPrefix) && isClosed == closed {
			out = append(out, store.RuleTask{Key: key, Description: d, Legacy: legacy})
		}
	}
	for id, t := range g.tasks {
		if strings.HasPrefix(t.createKey, store.CreatePushTask+":") {
			consider(id, t.row.Project, t.desc, t.row.Status == store.StatusDone || t.row.Status == store.StatusWontDo, false)
		}
	}
	for key, l := range g.legacy {
		consider(key, l.project, l.desc, l.closed, true)
	}
	slices.SortFunc(out, func(x, y store.RuleTask) int { return cmp.Compare(y.Key, x.Key) })
	return out[:min(len(out), limit)], nil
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
	for key, l := range g.legacy {
		if l.project == project && strings.Contains(l.desc, mark) && match(l.desc) {
			legacy = append(legacy, key)
		}
	}
	slices.SortFunc(legacy, func(x, y int64) int { return cmp.Compare(y, x) })
	return false, legacy, nil
}

// TaskByKey reads the row of a Gordon-only task or of a task Vikunja
// holds that has one (its status only).
func (g *fakeGordon) TaskByKey(_ context.Context, key int64) (int64, store.TaskRow, error) {
	defer g.lock()()
	if g.fail != nil {
		return 0, store.TaskRow{}, g.fail
	}
	if t, ok := g.tasks[key]; ok {
		return key, t.row, nil
	}
	if status, ok := g.vikunja[key]; ok {
		return key + firstGordonID*2, store.TaskRow{VikunjaID: key, Key: key, Status: status}, nil
	}
	return 0, store.TaskRow{}, pgx.ErrNoRows
}

func (g *fakeGordon) WithTaskStatus(ctx context.Context, _ string, key int64,
	fn func(context.Context, store.TaskStatus) error) error {
	_, row, err := g.TaskByKey(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return fn(ctx, "")
	}
	if err != nil {
		return err
	}
	return fn(ctx, row.Status)
}

// setStatus sets a Gordon-only task's status, as a decision does.
func (g *fakeGordon) setStatus(id int64, s store.TaskStatus) {
	defer g.lock()()
	g.tasks[id].row.Status = s
}

// fakeStarts is the inbox's synthetic deliveries: queued in order, each
// once.
type fakeStarts struct {
	queued []store.Delivery
	// fail fails every Enqueue and Queued.
	fail error
}

func (s *fakeStarts) Enqueue(_ context.Context, ds []store.Delivery) (int, error) {
	if s.fail != nil {
		return 0, s.fail
	}
	n := 0
	for _, d := range ds {
		if found, _ := s.Queued(context.Background(), d.DeliveryKey); !found {
			s.queued = append(s.queued, d)
			n++
		}
	}
	return n, nil
}

func (s *fakeStarts) Queued(_ context.Context, key string) (bool, error) {
	if s.fail != nil {
		return false, s.fail
	}
	return slices.ContainsFunc(s.queued, func(d store.Delivery) bool { return d.DeliveryKey == key }), nil
}

// keys are the queued deliveries' keys, in order.
func (s *fakeStarts) keys() []string {
	var out []string
	for _, d := range s.queued {
		out = append(out, d.DeliveryKey)
	}
	return out
}
