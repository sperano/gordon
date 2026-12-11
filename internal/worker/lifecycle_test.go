package worker

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/upstream"
)

func chainUpdate(id int64) event.Event {
	return event.Event{Kind: event.VikunjaTaskUpdated, RequestKey: "vikunja/task/1",
		Vikunja: &event.Vikunja{Task: event.Task{ID: id, ProjectID: 3}}}
}

// TestStateReaderReadsAChainsSubtasks: a chain parent in Doing is read
// with its subtasks and comments; any other task, a paused or done chain
// parent included, alone; a failed subtask read leaves the whole state
// unread (the router retries).
func TestStateReaderReadsAChainsSubtasks(t *testing.T) {
	parent := event.Task{ID: 1, ProjectID: 3, Labels: []string{"chain"}, Buckets: []string{"Doing"},
		Relations: event.Relations{Subtasks: []event.Related{{ID: 2}, {ID: 3}}}}
	paused, done := parent, parent
	paused.ID, paused.Buckets = 5, []string{"To-Do"}
	done.ID, done.Done = 6, true
	tasks := &fakeTasks{tasks: map[int64]event.Task{1: parent, 2: {ID: 2}, 3: {ID: 3}, 4: {ID: 4, ProjectID: 3},
		5: paused, 6: done}, comments: map[int64][]event.TaskComment{1: {{ID: 9, Author: "gordon"}}}}
	sr := StateReader{Config: profile.Defaults(), Tasks: tasks, Thread: tasks}
	st, err := sr.Read(context.Background(), chainUpdate(1), replay.Ledger{})
	if err != nil || st.Task == nil || len(st.Subtasks) != 2 || st.Subtasks[1].ID != 3 || len(st.Comments) != 1 {
		t.Fatalf("chain state %+v (%v)", st, err)
	}
	for _, id := range []int64{4, 5, 6} {
		tasks.reads = 0
		if st, err := sr.Read(context.Background(), chainUpdate(id), replay.Ledger{}); err != nil || st.Subtasks != nil || tasks.reads != 1 {
			t.Fatalf("task %d read %d times, subtasks %v (%v), want the task alone", id, tasks.reads, st.Subtasks, err)
		}
	}
	delete(tasks.tasks, 3)
	st, err = sr.Read(context.Background(), chainUpdate(1), replay.Ledger{})
	var ue *upstream.Error
	if st.Task != nil || !errors.As(err, &ue) || ue.Class != upstream.NotFound {
		t.Fatalf("missing subtask: task %v, err %v, want no state and the not-found read", st.Task, err)
	}
}

func TestStateReaderReadsCreatedTaskParents(t *testing.T) {
	cfg := profile.Defaults()
	project := cfg.Projects[0]
	created := event.Event{Kind: event.VikunjaTaskCreated,
		Vikunja: &event.Vikunja{Task: event.Task{ID: 1, ProjectID: project.VikunjaID}}}
	parent := event.Task{ID: 2, Labels: []string{cfg.Policy.ChainLabel}}
	tasks := &fakeTasks{tasks: map[int64]event.Task{
		1: {ID: 1, ProjectID: project.VikunjaID, Relations: event.Relations{Parents: []event.Related{{ID: 2}}}},
		2: parent,
	}}
	sr := StateReader{Config: cfg, Tasks: tasks, Thread: tasks}
	st, err := sr.Read(context.Background(), created, replay.Ledger{})
	if err != nil || !st.ParentsRead || len(st.Parents) != 1 || st.Parents[0].ID != parent.ID ||
		!st.Parents[0].HasLabel(cfg.Policy.ChainLabel) {
		t.Fatalf("parent state %+v (%v)", st, err)
	}
	delete(tasks.tasks, parent.ID)
	st, err = sr.Read(context.Background(), created, replay.Ledger{})
	var upstreamError *upstream.Error
	if err == nil || !errors.As(err, &upstreamError) || upstreamError.Class != upstream.NotFound || st.ParentsRead {
		t.Fatalf("failed parent read: state %+v, err %v", st, err)
	}
}

// barrierTasks answers a subtask read only once want reads are in flight
// together, and records the most it saw at once.
type barrierTasks struct {
	mu        sync.Mutex
	want, cur int
	most      int
	opened    bool
	all       chan struct{}
}

func (b *barrierTasks) Task(ctx context.Context, id int64) (event.Task, error) {
	b.mu.Lock()
	b.cur++
	b.most = max(b.most, b.cur)
	if b.cur == b.want && !b.opened {
		b.opened = true
		close(b.all)
	}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.cur--
		b.mu.Unlock()
	}()
	select {
	case <-b.all:
	case <-ctx.Done():
		return event.Task{}, ctx.Err()
	}
	return event.Task{ID: id}, nil
}

func (b *barrierTasks) TaskComments(context.Context, int64) ([]event.TaskComment, error) {
	return nil, nil
}

// TestReadSubtasksIsConcurrentAndBounded: a chain's subtask reads run
// together, chainReadFanOut at a time, so a sequential reader (which never
// gets the barrier's fan-out in flight) fails under the guard deadline.
func TestReadSubtasksIsConcurrentAndBounded(t *testing.T) {
	const guard = 5 * time.Second
	rels := make([]event.Related, 2*chainReadFanOut)
	for i := range rels {
		rels[i] = event.Related{ID: int64(i + 1)}
	}
	b := &barrierTasks{want: chainReadFanOut, all: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), guard)
	defer cancel()
	subs, err := StateReader{Tasks: b}.readSubtasks(ctx, rels)
	if err != nil {
		t.Fatalf("readSubtasks: %v", err)
	}
	for i, s := range subs {
		if s.ID != int64(i+1) {
			t.Fatalf("subtask %d is %d, want relation order", i, s.ID)
		}
	}
	if b.most != chainReadFanOut {
		t.Errorf("%d reads in flight at most, want %d", b.most, chainReadFanOut)
	}
}

type recordingExecutor struct{ executed []string }

func (r *recordingExecutor) Execute(_ context.Context, a action.Action) error {
	r.executed = append(r.executed, a.Key)
	return nil
}

func (r *recordingExecutor) Recover(context.Context, action.Action) (bool, error) { return true, nil }

// TestByProviderDefersAProviderWithoutWriter: a kind shared by Vikunja and
// GitHub targets runs the Vikunja writer and keeps a GitHub write queued.
func TestByProviderDefersAProviderWithoutWriter(t *testing.T) {
	v := &recordingExecutor{}
	b := ByProvider{Executors: map[string]Executor{upstream.ProviderVikunja: v}, Delay: time.Hour}
	vik := action.New(action.AddLabel, action.VikunjaTask(1), "x")
	if err := b.Execute(context.Background(), vik); err != nil || len(v.executed) != 1 {
		t.Fatalf("vikunja write: %v, executed %v", err, v.executed)
	}
	gh := action.New(action.AddLabel, action.PullRequest("o/r", 1), "x")
	err := b.Execute(context.Background(), gh)
	var d deferredError
	if !errors.As(err, &d) || d.delay != time.Hour || len(v.executed) != 1 {
		t.Fatalf("github write: %v, want deferred for an hour", err)
	}
	if applied, err := b.Recover(context.Background(), gh); applied || err != nil {
		t.Fatalf("Recover without a writer = %v, %v, want nothing applied", applied, err)
	}
}

// TestDoneBlockerStartsTheTaskItHeld: the done blocker's delivery queues
// a requeue of the task it blocked; that synthetic delivery is decided
// from the blocked task's fresh state and dispatches its run, executed
// with its start notice waiting for the submission.
func TestDoneBlockerStartsTheTaskItHeld(t *testing.T) {
	e := newEnv(t)
	blocked := eligible()
	blocked.Relations.BlockedBy = []event.Related{{ID: 9, ProjectID: 136, Done: true}}
	e.tasks.tasks[blocked.ID] = blocked
	e.tasks.tasks[9] = event.Task{ID: 9, ProjectID: 136, Done: true, Buckets: []string{"Done"},
		Relations: event.Relations{Blocking: []event.Related{{ID: blocked.ID, ProjectID: 3}}}}
	body := `{"event_name":"task.updated","data":{"task":{"id":9,"project_id":136,"done":true}}}`
	e.accept(t, storedDelivery(t, event.SourceVikunja, nil, body))
	if n := e.tick(t); n != 1 {
		t.Fatalf("decided %d deliveries, want the blocker's", n)
	}
	if n := e.count(t, `SELECT count(*) FROM inbox WHERE headers->>'X-Gordon-Synthetic' = 'requeue' AND state = 'pending'`); n != 1 {
		t.Fatalf("%d requeues pending, want the blocked task's", n)
	}
	if n := e.tick(t); n != 1 {
		t.Fatalf("decided %d deliveries, want the requeue", n)
	}
	name := implementName(t, e, blocked.ID)
	if n := e.count(t, `SELECT count(*) FROM runs WHERE name = $1`, name); n != 1 {
		t.Fatalf("run %s not recorded", name)
	}
	// The run's announcement is its start notice alone: the task's status
	// is the decision's, so no label or move waits with it.
	submit := action.New(action.SubmitTask, action.KelosTask("kelos-agents", name), "")
	start := action.Notice(action.VikunjaTask(blocked.ID), notice.Start, name)
	if n := e.count(t, `SELECT count(*) FROM actions WHERE after_key = $1`, submit.Key); n != 1 {
		t.Fatalf("%d actions wait for the submission, want the start notice", n)
	}
	if n := e.count(t, `SELECT count(*) FROM actions WHERE after_key = $1 AND key = $2`, submit.Key, start.Key); n != 1 {
		t.Fatal("the start notice does not wait for the submission")
	}
}
