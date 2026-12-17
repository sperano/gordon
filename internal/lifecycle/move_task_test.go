package lifecycle

import (
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// moveToDummy is the move-task of task 5 to project dummy (Vikunja 142).
func moveToDummy() action.Action {
	a := action.New(action.MoveTask, action.VikunjaTask(5), "142")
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
	if f.g.target != "vikunja/task/5" || f.g.key != a.Key {
		t.Errorf("lock %q %q, want vikunja/task/5 %q", f.g.target, f.g.key, a.Key)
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

// TestMoveTaskFailsPermanently: on a target that is no task, a task key
// naming no task, without a project id or name, or without the task
// rows, the action fails for good and the task stays where it is.
func TestMoveTaskFailsPermanently(t *testing.T) {
	f := moveFake(t)
	ex := executor(f, nil)
	onProject, missing := moveToDummy(), moveToDummy()
	onProject.Target, missing.Target = action.VikunjaProject(3), action.VikunjaTask(404)
	noID, noName := moveToDummy(), moveToDummy()
	noID.Value, noName.Detail = "dummy", ""
	for name, a := range map[string]action.Action{"a project": onProject, "no project id": noID, "no name": noName,
		"no task": missing} {
		if applied, err := ex.Recover(ctx, a); !worker.IsPermanent(err) || applied {
			t.Errorf("Recover on %s = %v, %v; want permanent, not applied", name, applied, err)
		}
		if err := ex.Execute(ctx, a); !worker.IsPermanent(err) {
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
	if err := ex.Execute(ctx, moveToDummy()); !worker.IsPermanent(err) || !errors.Is(err, errNoTaskMoves) {
		t.Errorf("no task rows: %v, want permanent %v", err, errNoTaskMoves)
	}
	if len(f.g.writes) != 0 || f.get(5).ProjectID != 3 {
		t.Errorf("writes %v, project %d; want none, 3", f.g.writes, f.get(5).ProjectID)
	}
}
