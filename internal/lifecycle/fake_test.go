package lifecycle

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/lifecycle/lifecycletest"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// fake is the executor's world: Gordon's tasks (the store fake), their
// threads, the ntfy sends' bookkeeping and the inbox's synthetic
// deliveries.
type fake struct {
	g      *fakeGordon
	thread *fakeThread
	sends  *fakeSends
	starts *fakeStarts
}

func newFake(*testing.T) *fake {
	return &fake{g: newGordon(), thread: newThread(testPolicy()), sends: newSends(), starts: &fakeStarts{}}
}

const gordon = "gordon"

// fakeNow is when the fake's comments are created and the notice log's
// attempts recorded.
var fakeNow = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

// testProjects are the configured projects: gordon (Vikunja 3, its new
// tasks assigned to claude-opus), vigie (4) and dummy (142).
func testProjects() []ProjectRef {
	return []ProjectRef{{Name: "gordon", VikunjaID: 3, AutoAssignVariant: "claude-opus"},
		{Name: "vigie", VikunjaID: 4}, {Name: "dummy", VikunjaID: 142}}
}

// projectName is the configured project of Vikunja id id, or a project
// Gordon does not configure.
func projectName(id int64) string {
	for _, p := range testProjects() {
		if p.VikunjaID == id {
			return p.Name
		}
	}
	return fmt.Sprintf("unconfigured-%d", id)
}

// put stores t as a task imported from Vikunja task t.ID, replacing any
// earlier one of its key: its project by Vikunja id, its Index its
// Gordon id (0: the next free one), its one assignee its agent, Done a
// done status, its labels, its creator, and its related tasks (each
// stored as a task of its own if it is not one yet).
func (f *fake) put(t Task) {
	if len(t.Assignees) > 1 {
		panic(fmt.Sprintf("task %d: a task has one agent, not %v", t.ID, t.Assignees))
	}
	row := store.TaskRow{Project: projectName(t.ProjectID), Title: t.Title, Status: store.StatusBacklog}
	if t.Done {
		row.Status = store.StatusDone
	}
	if len(t.Assignees) == 1 {
		row.Agent = t.Assignees[0].Username
	}
	gt := gordonTask{row: row, desc: t.Description}
	for _, l := range t.Labels {
		gt.labels = append(gt.labels, store.TaskLabel{Title: l.Title, CreatedBy: l.CreatedBy.Username})
	}
	slices.SortStableFunc(gt.labels, func(a, b store.TaskLabel) int { return strings.Compare(a.Title, b.Title) })
	f.g.addImported(t.ID, t.Index, t.CreatedBy.Username, gt)
	for kind, rs := range t.RelatedTasks {
		for _, r := range rs {
			if !f.has(r.ID) {
				f.put(Task{ID: r.ID, ProjectID: t.ProjectID, Title: r.Title, Index: r.Index, Done: r.Done})
			}
			f.g.mu.Lock()
			seeded := len(f.g.writes)
			_, err := f.g.setEdge(t.ID, kind, r.ID, false)
			f.g.writes = f.g.writes[:seeded] // seeding is no write
			f.g.mu.Unlock()
			if err != nil {
				panic(err)
			}
		}
	}
}

func (f *fake) has(key int64) bool {
	defer f.g.lock()()
	return f.g.exists(key)
}

// get reads task id as the executor does.
func (f *fake) get(id int64) Task {
	g, ok, err := f.g.GordonTaskByKey(context.Background(), id)
	if err != nil || !ok {
		panic(fmt.Sprintf("task %d: %v, found %v", id, err, ok))
	}
	return (&Executor{Policy: testPolicy(), Projects: testProjects()}).gordonTask(g)
}

// runs serves RunInfo from a map.
type runs map[string]store.RunInfo

func (r runs) RunInfo(_ context.Context, name string) (store.RunInfo, error) {
	if i, ok := r[name]; ok {
		return i, nil
	}
	return store.RunInfo{}, fmt.Errorf("%w: %s", store.ErrUnknownRun, name)
}

// noLock is a Locker for tests that run one executor.
type noLock struct{}

func (noLock) WithTargetLock(ctx context.Context, _ string, fn func(context.Context) error) error {
	return fn(ctx)
}

// testPolicy is the executors' policy in these tests.
func testPolicy() profile.Policy {
	p := profile.Defaults().Policy
	p.VikunjaWebURL = "https://vikunja.example"
	return p
}

// executor writes f's tasks, rows, threads and sends, and queues in its
// inbox.
func executor(f *fake, rs runs) *Executor {
	return &Executor{Policy: testPolicy(), Agents: []string{"claude-opus", "gpt-sol"}, Runs: rs, Lock: noLock{},
		Notices: lifecycletest.New(fakeNow), Thread: f.thread, Sends: f.sends, Namespace: "kelos-agents",
		Gordon: f.g, Tasks: f.g, PushRows: f.g, MajorRows: f.g, Starts: f.starts, TaskAgents: f.g, TaskMoves: f.g,
		Projects: testProjects()}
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
