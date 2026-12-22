package worker

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// fakeResources serves task rows' choices by Gordon id and records each
// read.
type fakeResources struct {
	rows  map[int64]route.Resources
	err   error
	reads []int64
}

func (f *fakeResources) TaskResources(_ context.Context, id int64) (route.Resources, error) {
	f.reads = append(f.reads, id)
	return f.rows[id], f.err
}

// taskUpdatedEvent is task 5's update in the first configured project.
func taskUpdatedEvent(cfg profile.Config) event.Event {
	return event.Event{Kind: event.TaskUpdated,
		OnTask: &event.OnTask{Task: event.Task{ID: 5, ProjectID: cfg.Projects[0].ID}}}
}

// TestStateReaderReadsTheTaskRowsChoices: a read task comes with its
// row's cores and memory choices, read by its Gordon id; a task without
// a row or choice with none (read, not nil).
func TestStateReaderReadsTheTaskRowsChoices(t *testing.T) {
	cfg := profiletest.Defaults()
	for _, tc := range []struct {
		name string
		rows map[int64]route.Resources
		want route.Resources
	}{
		{"row with choices", map[int64]route.Resources{5: {Cores: "cores:8", Memory: "memory:16"}},
			route.Resources{Cores: "cores:8", Memory: "memory:16"}},
		{"no row", nil, route.Resources{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := &fakeResources{rows: tc.rows}
			st, err := StateReader{Config: cfg, Tasks: taskFive(), Resources: res}.Read(context.Background(),
				taskUpdatedEvent(cfg), replay.Ledger{})
			if err != nil || st.Task == nil || st.TaskResources == nil || *st.TaskResources != tc.want {
				t.Fatalf("state task %+v resources %+v (%v), want %+v", st.Task, st.TaskResources, err, tc.want)
			}
			if !slices.Equal(res.reads, []int64{5}) {
				t.Errorf("reads %v, want [5]", res.reads)
			}
		})
	}
}

// TestStateReaderTaskChoicesFailures: a failed choices read fails the
// read (the decision is retried) and leaves them unread; without a
// reader, or without a task read, none are read.
func TestStateReaderTaskChoicesFailures(t *testing.T) {
	cfg := profiletest.Defaults()
	down := errors.New("rows down")
	st, err := StateReader{Config: cfg, Tasks: taskFive(), Resources: &fakeResources{err: down}}.Read(context.Background(),
		taskUpdatedEvent(cfg), replay.Ledger{})
	if !errors.Is(err, down) || st.TaskResources != nil || st.Task == nil {
		t.Errorf("failed read: task %+v resources %+v, %v; want the task, no choices and the error", st.Task, st.TaskResources, err)
	}
	st, err = StateReader{Config: cfg, Tasks: taskFive()}.Read(context.Background(), taskUpdatedEvent(cfg), replay.Ledger{})
	if err != nil || st.Task == nil || st.TaskResources != nil {
		t.Errorf("no reader: task %+v resources %+v, %v; want the task alone", st.Task, st.TaskResources, err)
	}
	unavailable := taskFive()
	unavailable.down = true
	res := &fakeResources{}
	st, _ = StateReader{Config: cfg, Tasks: unavailable, Resources: res}.Read(context.Background(), taskUpdatedEvent(cfg),
		replay.Ledger{})
	if st.TaskResources != nil || len(res.reads) != 0 {
		t.Errorf("task unread: resources %+v after %v reads, want none", st.TaskResources, res.reads)
	}
}
