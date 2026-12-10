package worker

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// readLog records the order of a state read's reads.
type readLog struct {
	mu    sync.Mutex
	reads []string
}

func (l *readLog) add(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reads = append(l.reads, s)
}

// loggedTasks is fakeTasks logging each task read.
type loggedTasks struct {
	*fakeTasks
	log *readLog
}

func (f loggedTasks) Task(ctx context.Context, id int64) (event.Task, error) {
	f.log.add(fmt.Sprintf("task %d", id))
	return f.fakeTasks.Task(ctx, id)
}

// loggedSubtasks answers every agent subtask read with items, logging it.
type loggedSubtasks struct {
	items []route.AgentSubtask
	log   *readLog
}

func (f loggedSubtasks) AgentSubtasksOf(_ context.Context, task int64) (route.AgentSubtasks, error) {
	f.log.add(fmt.Sprintf("agent subtasks %d", task))
	return route.AgentSubtasks{Items: f.items}, nil
}

func (f loggedSubtasks) FiredWakeOf(context.Context, int64, int64) (route.FiredWake, error) {
	return route.FiredWake{}, nil
}

// TestStateReaderReadsAgentSubtasksLast: a chain parent's agent subtasks
// are read after the parent and every subtask the chain reads in
// Vikunja, so a child the chain sees is one whose proposal link the read
// sees too (its create-task action links it before relating it).
func TestStateReaderReadsAgentSubtasksLast(t *testing.T) {
	parent := event.Task{ID: 1, ProjectID: 3, Labels: []string{"chain"}, Buckets: []string{"Doing"},
		Relations: event.Relations{Subtasks: []event.Related{{ID: 2}, {ID: 4}}}}
	log := &readLog{}
	tasks := loggedTasks{&fakeTasks{tasks: map[int64]event.Task{1: parent, 2: {ID: 2}, 4: {ID: 4}}}, log}
	proposal := route.AgentSubtask{ID: 9, State: route.ProposalProposed, Subtask: 4}
	sr := StateReader{Config: profile.Defaults(), Tasks: tasks, Thread: tasks,
		Subtasks: loggedSubtasks{items: []route.AgentSubtask{proposal}, log: log}}
	st, err := sr.Read(context.Background(), chainUpdate(1), replay.Ledger{})
	if err != nil || len(st.Subtasks) != 2 || st.AgentSubtasks == nil {
		t.Fatalf("chain state %+v (%v)", st, err)
	}
	last := log.reads[len(log.reads)-1]
	if last != "agent subtasks 1" || !slices.Contains(log.reads, "task 4") {
		t.Errorf("reads %v, want the agent subtasks read after every task read", log.reads)
	}
}
