package lifecycle

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// taskProjects are the task rows' projects by Vikunja id; a task missing
// from it has no row. target and key record the last lock taken;
// superseded reports every action superseded.
type taskProjects struct {
	rows        map[int64]string
	superseded  bool
	target, key string
}

func (p *taskProjects) TaskProject(_ context.Context, id int64) (string, error) {
	project, ok := p.rows[id]
	if !ok {
		return "", store.ErrNoTaskRow
	}
	return project, nil
}

// WithMoveTask runs move and then writes the row, as the store does
// under the lock; a task without a row is only moved.
func (p *taskProjects) WithMoveTask(ctx context.Context, target, key string, id int64, project string,
	move func(context.Context) error) (bool, error) {
	p.target, p.key = target, key
	if p.superseded {
		return true, nil
	}
	if err := move(ctx); err != nil {
		return false, err
	}
	if _, ok := p.rows[id]; ok {
		p.rows[id] = project
	}
	return false, nil
}

// moveToDummy is the move-task of task 5 to project dummy (Vikunja 142).
func moveToDummy() action.Action {
	a := action.New(action.MoveTask, action.VikunjaTask(5), "142")
	a.Key += ":web-k1"
	a.Detail = "dummy"
	return a
}

// moveFake has task 5 in project 3, in its To-Do bucket.
func moveFake(t *testing.T) *fakeVikunja {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Title: "Misfiled", Labels: []Label{{ID: 1, Title: "in progress"}}})
	return f
}

// TestMoveTask: the Vikunja task is sent back whole with its project
// changed and no bucket, the row's project written under the task's
// lock keyed by the action, and once done the action is recovered as
// applied and writes nothing again.
func TestMoveTask(t *testing.T) {
	f := moveFake(t)
	ex := executor(f, nil)
	rows := &taskProjects{rows: map[int64]string{5: "sillage"}}
	ex.TaskMoves = rows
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
	var sent map[string]any
	if err := json.Unmarshal([]byte(f.updateBodies[0]), &sent); err != nil {
		t.Fatal(err)
	}
	if _, ok := sent["bucket_id"]; ok || sent["project_id"] != float64(142) {
		t.Errorf("update body %s, want project_id 142 and no bucket_id", f.updateBodies[0])
	}
	if rows.rows[5] != "dummy" || rows.target != "vikunja/task/5" || rows.key != a.Key {
		t.Errorf("row %q under lock %q %q, want dummy under vikunja/task/5 %q", rows.rows[5], rows.target, rows.key, a.Key)
	}
	if want := []string{"POST /tasks/5"}; !slices.Equal(f.writes, want) {
		t.Errorf("writes %v, want %v", f.writes, want)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(f.writes) != 1 {
		t.Errorf("Execute again = %v, writes %v, want none added", err, f.writes)
	}
}

// TestMoveTaskRowOnly: a task Vikunja already has in the project but
// whose row still names the old one (a write interrupted between the
// two) is not applied; executing it writes only the row.
func TestMoveTaskRowOnly(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 142})
	ex := executor(f, nil)
	rows := &taskProjects{rows: map[int64]string{5: "sillage"}}
	ex.TaskMoves = rows
	a := moveToDummy()
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v, want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || rows.rows[5] != "dummy" || len(f.writes) != 0 {
		t.Errorf("Execute = %v, row %q, writes %v; want the row only", err, rows.rows[5], f.writes)
	}
}

// TestMoveTaskWithoutRow: a task without a row yet is moved in Vikunja,
// which the task sync reads its row's project from, and is then applied.
func TestMoveTaskWithoutRow(t *testing.T) {
	f := moveFake(t)
	ex := executor(f, nil)
	ex.TaskMoves = &taskProjects{rows: map[int64]string{}}
	a := moveToDummy()
	if err := ex.Execute(ctx, a); err != nil || f.get(5).ProjectID != 142 {
		t.Fatalf("Execute = %v, project %d; want moved to 142", err, f.get(5).ProjectID)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Errorf("Recover = %v, %v, want applied", applied, err)
	}
}

// TestMoveTaskSuperseded: a move a later one of the task supersedes
// writes nothing.
func TestMoveTaskSuperseded(t *testing.T) {
	f := moveFake(t)
	ex := executor(f, nil)
	rows := &taskProjects{rows: map[int64]string{5: "sillage"}, superseded: true}
	ex.TaskMoves = rows
	if err := ex.Execute(ctx, moveToDummy()); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 0 || rows.rows[5] != "sillage" || f.get(5).ProjectID != 3 {
		t.Errorf("writes %v, row %q, project %d; want nothing moved", f.writes, rows.rows[5], f.get(5).ProjectID)
	}
}

// TestMoveTaskFailsPermanently: on a target that is no task, without a
// project id or name, or without the task rows, the action fails for
// good and the task stays where it is.
func TestMoveTaskFailsPermanently(t *testing.T) {
	f := moveFake(t)
	ex := executor(f, nil)
	ex.TaskMoves = &taskProjects{rows: map[int64]string{5: "sillage"}}
	onProject := moveToDummy()
	onProject.Target = action.VikunjaProject(3)
	noID, noName := moveToDummy(), moveToDummy()
	noID.Value, noName.Detail = "dummy", ""
	for name, a := range map[string]action.Action{"a project": onProject, "no project id": noID, "no name": noName} {
		if applied, err := ex.Recover(ctx, a); !worker.IsPermanent(err) || applied {
			t.Errorf("Recover on %s = %v, %v; want permanent, not applied", name, applied, err)
		}
		if err := ex.Execute(ctx, a); !worker.IsPermanent(err) {
			t.Errorf("Execute on %s = %v, want permanent", name, err)
		}
	}
	ex.TaskMoves = nil
	if err := ex.Execute(ctx, moveToDummy()); !worker.IsPermanent(err) {
		t.Errorf("no task rows: %v, want permanent", err)
	}
	if len(f.writes) != 0 || f.get(5).ProjectID != 3 {
		t.Errorf("writes %v, project %d; want none, 3", f.writes, f.get(5).ProjectID)
	}
}
