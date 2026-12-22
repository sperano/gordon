package lifecycle

import (
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// moveToDummy is the move-task of task 5 to project dummy (id 142).
func moveToDummy() action.Action {
	a := action.New(action.MoveTask, action.Task(5), "142")
	a.Key += ":web-k1"
	a.Detail = "dummy"
	return a
}

// moveFake has task 5, imported from Vikunja, in project gordon.
func moveFake(t *testing.T) *fake {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Title: "Misfiled", Labels: []Label{{Title: "in progress"}}})
	return f
}

// TestMoveTask: the row's project is written under the task's lock keyed
// by the action, the task otherwise kept, and once done the action is
// recovered as applied and writes nothing again.
func TestMoveTask(t *testing.T) {
	f := moveFake(t)
	ex := executor(f, nil)
	a := moveToDummy()
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v, want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got := f.get(5); got.ProjectID != 142 || got.Title != "Misfiled" || !slices.Equal(labels(got), []string{"in progress"}) {
		t.Errorf("task %+v, want it kept in project 142", got)
	}
	if f.g.target != "task/5" || f.g.key != a.Key {
		t.Errorf("lock %q %q, want task/5 %q", f.g.target, f.g.key, a.Key)
	}
	wantWrites := []string{"project 5 dummy"}
	if !slices.Equal(f.g.writes, wantWrites) {
		t.Errorf("writes %v, want %v", f.g.writes, wantWrites)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || !slices.Equal(f.g.writes, wantWrites) {
		t.Errorf("Execute again = %v, writes %v, want none added", err, f.g.writes)
	}
}

// TestMoveTaskSuperseded: a move a later one of the task supersedes
// writes nothing.
func TestMoveTaskSuperseded(t *testing.T) {
	f := moveFake(t)
	f.g.superseded = true
	ex := executor(f, nil)
	if err := ex.Execute(ctx, moveToDummy()); err != nil {
		t.Fatal(err)
	}
	if len(f.g.writes) != 0 || f.get(5).ProjectID != 3 {
		t.Errorf("writes %v, project %d; want nothing moved", f.g.writes, f.get(5).ProjectID)
	}
}

// TestMoveTaskFailsPermanently: on a target that is no task, a Gordon id
// naming no task, without a project id or name, or without the task
// rows, the action fails for good and the task stays where it is.
func TestMoveTaskFailsPermanently(t *testing.T) {
	f := moveFake(t)
	ex := executor(f, nil)
	onProject, missing := moveToDummy(), moveToDummy()
	onProject.Target, missing.Target = action.TaskProject(3), action.Task(404)
	noID, noName := moveToDummy(), moveToDummy()
	noID.Value, noName.Detail = "dummy", ""
	for name, a := range map[string]action.Action{"a project": onProject, "no project id": noID, "no name": noName,
		"no task": missing} {
		if applied, err := ex.Recover(ctx, a); !outcome.IsPermanent(err) || applied {
			t.Errorf("Recover on %s = %v, %v; want permanent, not applied", name, applied, err)
		}
		if err := ex.Execute(ctx, a); !outcome.IsPermanent(err) {
			t.Errorf("Execute on %s = %v, want permanent", name, err)
		}
	}
	if err := ex.Execute(ctx, missing); !errors.Is(err, store.ErrNoTask) {
		t.Errorf("Execute on no task = %v, want ErrNoTask", err)
	}
	want := `permanent: move-task needs a project id and a project name: "dummy", "dummy"`
	if err := ex.Execute(ctx, noID); err == nil || err.Error() != want {
		t.Errorf("Execute without a project id = %v, want %q", err, want)
	}
	ex.TaskMoves = nil
	if err := ex.Execute(ctx, moveToDummy()); !outcome.IsPermanent(err) || !errors.Is(err, errNoTaskMoves) {
		t.Errorf("no task rows: %v, want permanent %v", err, errNoTaskMoves)
	}
	if len(f.g.writes) != 0 || f.get(5).ProjectID != 3 {
		t.Errorf("writes %v, project %d; want none, 3", f.g.writes, f.get(5).ProjectID)
	}
}

// TestMoveTaskWaitsForLiveRuns: while a run of the task is live
// (the run of the agent moving its own task), the move is deferred,
// naming the runs, and writes nothing; once they ended it moves the
// task.
func TestMoveTaskWaitsForLiveRuns(t *testing.T) {
	f := moveFake(t)
	f.g.live = map[int64][]string{5: {"grdn-5-gordon-impl-opus", "grdn-5-gordon-impl-opus-2"}}
	ex := executor(f, nil)
	err := ex.Execute(ctx, moveToDummy())
	if limit, ok := outcome.DeferredLimit(err); !ok || limit != "" || !errors.Is(err, errMoveRunLive) {
		t.Fatalf("Execute with live runs = %v, want deferred %v", err, errMoveRunLive)
	}
	want := "deferred: a run of the task is live: grdn-5-gordon-impl-opus, grdn-5-gordon-impl-opus-2"
	if err.Error() != want {
		t.Errorf("error %q, want %q", err, want)
	}
	if len(f.g.writes) != 0 || f.get(5).ProjectID != 3 {
		t.Fatalf("writes %v, project %d; want nothing moved yet", f.g.writes, f.get(5).ProjectID)
	}
	f.g.live = nil
	if err := ex.Execute(ctx, moveToDummy()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.g.writes, []string{"project 5 dummy"}) || f.get(5).ProjectID != 142 {
		t.Errorf("writes %v, project %d; want moved to 142", f.g.writes, f.get(5).ProjectID)
	}
}

// TestMoveTaskCancelledInReview: a task in review or ready to merge
// (its run opened a pull request in the old project's repository) is
// not moved: the action is cancelled.
func TestMoveTaskCancelledInReview(t *testing.T) {
	for _, status := range []store.TaskStatus{store.StatusReview, store.StatusReadyToMerge} {
		t.Run(string(status), func(t *testing.T) {
			f := moveFake(t)
			f.g.tasks[5].row.Status = status
			err := executor(f, nil).Execute(ctx, moveToDummy())
			if err == nil || err.Error() != "cancelled: "+moveCancelledInReview {
				t.Errorf("Execute = %v, want cancelled: %s", err, moveCancelledInReview)
			}
			if len(f.g.writes) != 0 || f.get(5).ProjectID != 3 {
				t.Errorf("writes %v, project %d; want nothing moved", f.g.writes, f.get(5).ProjectID)
			}
		})
	}
}

// TestMoveTaskLiveRunBeforeReview: a task in review with a live run
// is deferred, not cancelled, and once the run ended the move is
// cancelled without writing anything.
func TestMoveTaskLiveRunBeforeReview(t *testing.T) {
	f := moveFake(t)
	f.g.tasks[5].row.Status = store.StatusReview
	f.g.live = map[int64][]string{5: {"grdn-5-gordon-impl-opus"}}
	ex := executor(f, nil)
	err := ex.Execute(ctx, moveToDummy())
	if _, ok := outcome.DeferredLimit(err); !ok || !errors.Is(err, errMoveRunLive) {
		t.Fatalf("Execute with a live run = %v, want deferred %v", err, errMoveRunLive)
	}
	f.g.live = nil
	err = ex.Execute(ctx, moveToDummy())
	if err == nil || err.Error() != "cancelled: "+moveCancelledInReview {
		t.Errorf("Execute once the run ended = %v, want cancelled: %s", err, moveCancelledInReview)
	}
	if len(f.g.writes) != 0 || f.get(5).ProjectID != 3 {
		t.Errorf("writes %v, project %d; want nothing moved", f.g.writes, f.get(5).ProjectID)
	}
}

// TestMoveTaskReadFailures: a failed read of the live runs or of the
// task row writes nothing and is retried (neither permanent nor
// deferred).
func TestMoveTaskReadFailures(t *testing.T) {
	boom := errors.New("boom")
	f := moveFake(t)
	f.g.failLive = boom
	err := executor(f, nil).Execute(ctx, moveToDummy())
	if !errors.Is(err, boom) || outcome.IsPermanent(err) || err.Error() != "reading the task's live runs: boom" {
		t.Errorf("live runs read = %v, want retried %v", err, boom)
	}
	if _, ok := outcome.DeferredLimit(err); ok {
		t.Errorf("live runs read = %v, want no deferral", err)
	}
	g := moveFake(t)
	ex := executor(g, nil)
	ex.Tasks = &fakeRows{err: boom}
	err = ex.Execute(ctx, moveToDummy())
	if !errors.Is(err, boom) || outcome.IsPermanent(err) || err.Error() != "reading the task row: boom" {
		t.Errorf("row read = %v, want retried %v", err, boom)
	}
	if len(f.g.writes)+len(g.g.writes) != 0 {
		t.Errorf("writes %v %v, want none", f.g.writes, g.g.writes)
	}
}
