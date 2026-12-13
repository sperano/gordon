package lifecycle

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

func relationAction(task int64, value string, remove bool) action.Action {
	a := action.New(action.SetRelation, action.VikunjaTask(task), value)
	if remove {
		a.Key += ":" + route.DetailRemove
		a.Detail = route.DetailRemove
	}
	return a
}

func TestSetRelationAddsOnce(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.put(Task{ID: 7, ProjectID: 3})
	ex := executor(f, nil)
	a := relationAction(5, "blocked:7", false)
	for range 2 {
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.get(5).RelatedTasks["blocked"]; len(got) != 1 || got[0].ID != 7 {
		t.Fatalf("blocked %+v, want task 7 once", got)
	}
	if want := []string{"relation 5 blocked 7 remove=false"}; !slices.Equal(f.g.writes, want) {
		t.Errorf("writes %v, want %v: the second execution found it applied", f.g.writes, want)
	}
}

func TestSetRelationRemoves(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3, RelatedTasks: map[string][]Related{"subtask": {{ID: 7}, {ID: 8}}}})
	ex := executor(f, nil)
	a := relationAction(5, "subtask:7", true)
	for range 2 {
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.get(5).RelatedTasks["subtask"]; len(got) != 1 || got[0].ID != 8 {
		t.Fatalf("subtasks %+v, want only task 8", got)
	}
	if want := []string{"relation 5 subtask 7 remove=true"}; !slices.Equal(f.g.writes, want) {
		t.Errorf("writes %v, want %v", f.g.writes, want)
	}
}

// TestRemoveRelationGoneIsRemoved: removing a relation the tasks do not
// have writes nothing, and is applied once both tasks' updates are
// queued.
func TestRemoveRelationGoneIsRemoved(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.put(Task{ID: 7, ProjectID: 3})
	ex := executor(f, nil)
	a := relationAction(5, "related:7", true)
	if err := ex.Execute(ctx, a); err != nil || len(f.g.writes) != 0 || len(f.starts.queued) != 2 {
		t.Fatalf("Execute = %v, writes %v, queued %v; want nil, none, both updates", err, f.g.writes, f.starts.keys())
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v; want applied", applied, err)
	}
}

// TestSetRelationToNoTask: a relation to a task key naming no task is
// the store's ErrNoTask, and writes nothing.
func TestSetRelationToNoTask(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	err := executor(f, nil).Execute(ctx, relationAction(5, "blocked:404", false))
	if !errors.Is(err, store.ErrNoTask) || !worker.IsPermanent(err) || len(f.g.writes) != 0 {
		t.Fatalf("Execute = %v, writes %v; want a permanent ErrNoTask, none", err, f.g.writes)
	}
}

func TestSetRelationRefusesMalformedValues(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	for _, v := range []string{"blocked", "blocked:x", ":7", "blocked:0", "blocked:-1"} {
		if err := ex.Execute(ctx, relationAction(5, v, false)); !worker.IsPermanent(err) {
			t.Errorf("value %q: %v, want permanent", v, err)
		}
	}
	if err := ex.Execute(ctx, action.New(action.SetRelation, action.VikunjaComment(5), "blocked:7")); !worker.IsPermanent(err) {
		t.Errorf("comment target: %v, want permanent", err)
	}
}

// TestTrustedLabelIsTheCreatorsOwn: a merge-when-green's label on a task
// imported from Vikunja is the trusted creator's: another creator's
// label of the title does not count as it and becomes the trusted
// creator's, once.
func TestTrustedLabelIsTheCreatorsOwn(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Labels: []Label{{Title: "auto-merge", CreatedBy: User{Username: "mallory"}}}})
	ex := executor(f, nil)
	a := action.New(action.AddLabel, action.VikunjaTask(5), "auto-merge")
	a.Detail = route.DetailTrusted
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v; want not applied: mallory's label is not the trusted one", applied, err)
	}
	for range 2 {
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	got := f.g.get(5)
	if want := []store.TaskLabel{{Title: "auto-merge", CreatedBy: "eric"}}; !reflect.DeepEqual(got.labels, want) ||
		!got.row.AutoMerge {
		t.Fatalf("labels %+v, auto-merge %v; want %+v, on", got.labels, got.row.AutoMerge, want)
	}
	if want := []string{"label 5 auto-merge true by eric"}; !slices.Equal(f.g.writes, want) {
		t.Fatalf("writes %v, want %v: the second execution found it applied", f.g.writes, want)
	}
}

// TestTrustedLabelWithoutATrustedCreator: with no trusted creator
// configured, a trusted add-label fails for good, read or written, and
// writes nothing: the label could never count as trusted.
func TestTrustedLabelWithoutATrustedCreator(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	ex.Policy.AutoMergeLabelCreator = ""
	a := action.New(action.AddLabel, action.VikunjaTask(5), "auto-merge")
	a.Detail = route.DetailTrusted
	const want = `permanent: no trusted creator configured for label "auto-merge"`
	if applied, err := ex.Recover(ctx, a); applied || !worker.IsPermanent(err) || err.Error() != want {
		t.Fatalf("Recover = %v, %v; want a permanent %q", applied, err, want)
	}
	if err := ex.Execute(ctx, a); !worker.IsPermanent(err) || err.Error() != want {
		t.Fatalf("Execute = %v, want a permanent %q", err, want)
	}
	if len(f.g.writes) != 0 {
		t.Fatalf("writes %v, want none", f.g.writes)
	}
}
