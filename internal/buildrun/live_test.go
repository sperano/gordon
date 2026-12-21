package buildrun

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildtask"
	"github.com/sperano/gordon/internal/kelos"
)

// TestLiveTasksListsTheBuildTasksNotEnded: a Task running or with no
// phase yet is live, one succeeded or failed is not, nor one whose
// labels name no build attempt.
func TestLiveTasksListsTheBuildTasksNotEnded(t *testing.T) {
	srv, k := kelosClient(t)
	srv.Put(ownedTask("t-running", buildtask.Owner{BuildID: "b1", Attempt: 1}))
	srv.SetPhase("t-running", kelos.PhaseRunning)
	srv.Put(ownedTask("t-new", buildtask.Owner{BuildID: "b2", Attempt: 2}))
	srv.Put(ownedTask("t-done", buildtask.Owner{BuildID: "b3", Attempt: 1}))
	srv.SetPhase("t-done", kelos.PhaseSucceeded)
	srv.Put(ownedTask("t-failed", buildtask.Owner{BuildID: "b4", Attempt: 1}))
	srv.SetPhase("t-failed", kelos.PhaseFailed)
	bad := ownedTask("t-bad", buildtask.Owner{BuildID: "b5", Attempt: 1})
	bad.Metadata.Labels[buildtask.LabelAttempt] = "zero"
	srv.Put(bad)
	live, err := LiveTasks{Kelos: k}.Live(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(live))
	for i, r := range live {
		got[i] = r.BuildID + "/" + r.TaskName
	}
	slices.Sort(got)
	if want := []string{"b1/t-running", "b2/t-new"}; !slices.Equal(got, want) {
		t.Fatalf("Live = %v, want %v", got, want)
	}
}

// TestLiveTasksKeepsTheTaskUID: the ref carries the Task's UID.
func TestLiveTasksKeepsTheTaskUID(t *testing.T) {
	srv, k := kelosClient(t)
	task := ownedTask("t1", buildtask.Owner{BuildID: "b1", Attempt: 1})
	task.Metadata.UID = "uid-1"
	srv.Put(task)
	live, err := LiveTasks{Kelos: k}.Live(context.Background())
	want := []buildqueue.TaskRef{{BuildID: "b1", TaskName: "t1", TaskUID: "uid-1"}}
	if err != nil || !slices.Equal(live, want) {
		t.Fatalf("Live = %+v, %v; want %+v", live, err, want)
	}
}

type failingLister struct{ err error }

func (f failingLister) List(context.Context, string) ([]kelos.Task, error) { return nil, f.err }

func TestLiveTasksReportsAFailedList(t *testing.T) {
	_, err := LiveTasks{Kelos: failingLister{errBoom}}.Live(context.Background())
	if !errors.Is(err, errBoom) || err.Error() != "list build tasks: boom" {
		t.Fatalf("err = %v, want list build tasks: boom", err)
	}
}
