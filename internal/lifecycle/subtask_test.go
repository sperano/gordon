package lifecycle

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

const subtaskKey = "mcp-create_subtask-r1"

func subtaskAction(t *testing.T, title string) action.Action {
	t.Helper()
	raw, err := json.Marshal(route.SubtaskSpec{Title: title, Description: "<p>Do it.</p>"})
	if err != nil {
		t.Fatal(err)
	}
	a := action.New(action.CreateSubtask, action.VikunjaTask(5), subtaskKey)
	a.Detail = string(raw)
	return a
}

// subtaskWorld is the parent, Vikunja task 5 of project 3, and an
// executor creating in Gordon.
func subtaskWorld(t *testing.T) (*fakeVikunja, *Executor, *fakeGordon) {
	t.Helper()
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3, Title: "parent"})
	g := newGordon()
	g.vikunja[5] = store.StatusRunning
	return f, withGordon(executor(f, nil), g, &fakeStarts{}), g
}

// TestCreateSubtask: the subtask is created in Gordon, in the parent's
// project, under the action's create key, and related to the parent
// there; nothing is written to Vikunja; once done the action is
// recovered as applied, and a repeat creates nothing more.
func TestCreateSubtask(t *testing.T) {
	f, ex, g := subtaskWorld(t)
	a := subtaskAction(t, "Child")
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v; want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	id := onlyCreated(t, g)
	got := g.get(id)
	want := gordonTask{createKey: "subtask:5/" + subtaskKey, desc: "<p>Do it.</p>", row: store.TaskRow{Key: id,
		Project: "gordon", Title: "Child", Status: store.StatusBacklog, Mode: store.ModeDo}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("subtask %+v\nwant %+v", got, want)
	}
	if has, _ := g.HasKeyedRelation(ctx, 5, store.VikunjaSubtask, id); !has || len(f.writes) != 0 {
		t.Fatalf("subtask of 5 %v, Vikunja writes %v; want related, no write", has, f.writes)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v; want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(g.ids()) != 1 {
		t.Fatalf("repeat: %v, %d tasks", err, len(g.ids()))
	}
}

// TestCreateSubtaskLostRelationIsRetried: a subtask created whose
// relation was lost is not applied, and the retry relates it without a
// second task.
func TestCreateSubtaskLostRelationIsRetried(t *testing.T) {
	_, ex, g := subtaskWorld(t)
	a := subtaskAction(t, "Child")
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	id := onlyCreated(t, g)
	if _, err := g.SetKeyedRelation(ctx, 5, store.VikunjaSubtask, id, true); err != nil {
		t.Fatal(err)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v; want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if has, _ := g.HasKeyedRelation(ctx, 5, store.VikunjaSubtask, id); !has || len(g.ids()) != 1 {
		t.Fatalf("related %v, %d tasks; want related, one task", has, len(g.ids()))
	}
}

// TestCreateSubtaskFailures: a bad action (no title, no key, a garbled
// subtask, a project target) and a missing store fail for good, creating
// nothing; a failed create is retried.
func TestCreateSubtaskFailures(t *testing.T) {
	_, ex, g := subtaskWorld(t)
	noKey, garbled, project := subtaskAction(t, "Child"), subtaskAction(t, "Child"), subtaskAction(t, "Child")
	noKey.Value, garbled.Detail, project.Target = "", "{", action.VikunjaProject(3)
	for name, a := range map[string]action.Action{"no title": subtaskAction(t, " "), "no key": noKey,
		"garbled": garbled, "project target": project} {
		if err := ex.Execute(ctx, a); !worker.IsPermanent(err) || len(g.ids()) != 0 {
			t.Fatalf("%s: %v, %d tasks; want a permanent failure creating nothing", name, err, len(g.ids()))
		}
	}
	down := errors.New("db down")
	g.failCreate = down
	if err := ex.Execute(ctx, subtaskAction(t, "Child")); !errors.Is(err, down) || worker.IsPermanent(err) {
		t.Fatalf("create down: %v", err)
	}
	ex.Gordon = nil
	if err := ex.Execute(ctx, subtaskAction(t, "Child")); !worker.IsPermanent(err) {
		t.Fatalf("no store: %v", err)
	}
	if _, err := ex.Recover(ctx, subtaskAction(t, "Child")); !worker.IsPermanent(err) {
		t.Fatalf("Recover without a store: %v", err)
	}
}
