package worker

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// fakeLatest serves a latest run and records each read's Gordon id.
type fakeLatest struct {
	run   route.LatestRun
	err   error
	reads []int64
}

func (f *fakeLatest) LatestRun(_ context.Context, task int64) (route.LatestRun, error) {
	f.reads = append(f.reads, task)
	return f.run, f.err
}

// restartEvent is a restart command on task 5.
func restartEvent() event.Event {
	return event.Event{Kind: event.CommandTask, OnTask: &event.OnTask{Task: event.Task{ID: 5}},
		Command: &event.Command{Name: event.CommandRestart, Task: 5}}
}

// gordonTaskFive is task 5 read from its row.
func gordonTaskFive() *fakeTasks {
	return &fakeTasks{tasks: map[int64]event.Task{5: {ID: 5}}, comments: map[int64][]event.TaskComment{}}
}

// TestStateReaderReadsTheLatestRunOfARestart: a restart reads the task's
// latest run by its Gordon id; another command reads none.
func TestStateReaderReadsTheLatestRunOfARestart(t *testing.T) {
	cfg := profiletest.Defaults()
	latest := &fakeLatest{run: route.LatestRun{Name: "grdn-5-sillage-impl-opus", InboxID: 41, Finished: true}}
	st, err := StateReader{Config: cfg, Tasks: gordonTaskFive(), Latest: latest}.Read(context.Background(),
		restartEvent(), replay.Ledger{})
	if err != nil || st.LatestRun == nil || !reflect.DeepEqual(*st.LatestRun, latest.run) {
		t.Fatalf("latest run %+v, %v; want %+v", st.LatestRun, err, latest.run)
	}
	if !reflect.DeepEqual(latest.reads, []int64{5}) {
		t.Errorf("reads %v, want task 5", latest.reads)
	}
	cancel := restartEvent()
	cancel.Command.Name = event.CommandCancel
	latest.reads = nil
	if st, _ = (StateReader{Config: cfg, Tasks: gordonTaskFive(), Latest: latest}).Read(context.Background(), cancel,
		replay.Ledger{}); st.LatestRun != nil || len(latest.reads) != 0 {
		t.Errorf("a cancel read %v: %+v", latest.reads, st.LatestRun)
	}
}

// TestStateReaderLatestRunFailures: a failed read, or no reader, fails
// the read (the decision is retried) and leaves the latest run unread.
func TestStateReaderLatestRunFailures(t *testing.T) {
	cfg := profiletest.Defaults()
	down := errors.New("runs down")
	st, err := StateReader{Config: cfg, Tasks: gordonTaskFive(), Latest: &fakeLatest{err: down}}.Read(
		context.Background(), restartEvent(), replay.Ledger{})
	if !errors.Is(err, down) || st.LatestRun != nil {
		t.Errorf("failed read: %+v, %v", st.LatestRun, err)
	}
	st, err = StateReader{Config: cfg, Tasks: gordonTaskFive()}.Read(context.Background(), restartEvent(), replay.Ledger{})
	if !errors.Is(err, errNoLatestRuns) || st.LatestRun != nil {
		t.Errorf("no reader: %+v, %v", st.LatestRun, err)
	}
}
