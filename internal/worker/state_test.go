package worker

import (
	"context"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/upstream"
)

// TestStateReaderReadsACompleteChainsParents pins that a chain whose
// subtasks are all done also gets its parents read (the router closes a
// nested one), one with a subtask open or none at all does not, and a failed parent read
// leaves the whole state unread (the router retries).
func TestStateReaderReadsACompleteChainsParents(t *testing.T) {
	chain := event.Task{ID: 1, ProjectID: 3, Labels: []string{"chain"}, Buckets: []string{"Doing"},
		Relations: event.Relations{Subtasks: []event.Related{{ID: 2}}, Parents: []event.Related{{ID: 7}}}}
	tasks := &fakeTasks{tasks: map[int64]event.Task{1: chain, 2: {ID: 2, Done: true},
		7: {ID: 7, Labels: []string{"chain"}}}}
	sr := StateReader{Config: profile.Defaults(), Tasks: tasks}
	st, err := sr.Read(context.Background(), chainUpdate(1), replay.Ledger{})
	if err != nil || st.Task == nil || !st.ParentsRead || len(st.Parents) != 1 || st.Parents[0].ID != 7 ||
		!st.Parents[0].HasLabel("chain") {
		t.Fatalf("complete chain state %+v (%v), want its parent read", st, err)
	}
	tasks.tasks[2] = event.Task{ID: 2}
	st, err = sr.Read(context.Background(), chainUpdate(1), replay.Ledger{})
	if err != nil || st.Task == nil || st.ParentsRead || st.Parents != nil {
		t.Fatalf("open chain state %+v (%v), want no parents read", st, err)
	}
	tasks.tasks[2] = event.Task{ID: 2, Done: true}
	delete(tasks.tasks, 7)
	st, err = sr.Read(context.Background(), chainUpdate(1), replay.Ledger{})
	var ue *upstream.Error
	if st.Task != nil || st.ParentsRead || !errors.As(err, &ue) || ue.Class != upstream.NotFound {
		t.Fatalf("missing parent: state %+v, err %v, want no state and the not-found read", st, err)
	}
	// A chain with no subtasks is not complete: its missing parent is
	// never read, so the router decides no-tasks.
	empty := chain
	empty.Relations.Subtasks = nil
	tasks.tasks[1] = empty
	st, err = sr.Read(context.Background(), chainUpdate(1), replay.Ledger{})
	if err != nil || st.Task == nil || st.ParentsRead || st.Parents != nil || len(st.Subtasks) != 0 {
		t.Fatalf("empty chain state %+v (%v), want its parents unread", st, err)
	}
}
