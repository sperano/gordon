package lifecycle

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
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
	if want := []string{"PUT /tasks/5/relations"}; !slices.Equal(f.writes, want) {
		t.Errorf("writes %v, want %v: the second execution found it applied", f.writes, want)
	}
}

// TestSetRelationRecoversALostAnswer: a create whose answer was lost is
// found applied on the retry, never created twice.
func TestSetRelationRecoversALostAnswer(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.failNext["PUT ^/tasks/(\\d+)/relations$"] = true
	ex := executor(f, nil)
	a := relationAction(5, "related:7", false)
	if err := ex.Execute(ctx, a); err == nil {
		t.Fatal("the lost answer was a success")
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got := f.get(5).RelatedTasks["related"]; len(got) != 1 {
		t.Fatalf("related %+v, want task 7 once", got)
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
	if want := []string{"DELETE /tasks/5/relations/subtask/7"}; !slices.Equal(f.writes, want) {
		t.Errorf("writes %v, want %v", f.writes, want)
	}
}

func TestRemoveRelationGoneIsRemoved(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	if err := f.writer().RemoveRelation(ctx, 5, 7, "related"); err != nil {
		t.Fatalf("removing an absent relation: %v, want nil", err)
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

// TestTrustedLabelIsTheCreatorsOwn: a merge-when-green's label is the
// trusted creator's, whichever label of the title the listing gives
// first, and another creator's label on the task does not count as it.
func TestTrustedLabelIsTheCreatorsOwn(t *testing.T) {
	f := newFake(t)
	f.board()
	f.labels[4], f.labels[5] = f.labels[5], f.labels[4] // mallory's auto-merge listed first
	f.put(Task{ID: 5, ProjectID: 3, Labels: []Label{{ID: 6, Title: "auto-merge", CreatedBy: User{Username: "mallory"}}}})
	ex := executor(f, nil)
	a := action.New(action.AddLabel, action.VikunjaTask(5), "auto-merge")
	a.Detail = route.DetailTrusted
	for range 2 {
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	ids := []int64{}
	for _, l := range f.get(5).Labels {
		ids = append(ids, l.ID)
	}
	if want := []int64{6, 5}; !slices.Equal(ids, want) {
		t.Fatalf("labels %v, want mallory's and eric's (%v), eric's added once", ids, want)
	}
}

func TestTrustedLabelRefusals(t *testing.T) {
	f := newFake(t)
	f.board()
	f.labels = slices.DeleteFunc(f.labels, func(l Label) bool { return l.CreatedBy.Username == "eric" })
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	a := action.New(action.AddLabel, action.VikunjaTask(5), "auto-merge")
	a.Detail = route.DetailTrusted
	if err := ex.Execute(ctx, a); !worker.IsPermanent(err) {
		t.Errorf("no label by the trusted creator: %v, want permanent", err)
	}
	ex.Policy.AutoMergeLabelCreator = ""
	if err := ex.Execute(ctx, a); !worker.IsPermanent(err) {
		t.Errorf("no trusted creator configured: %v, want permanent", err)
	}
	if len(f.get(5).Labels) != 0 {
		t.Errorf("labels %+v, want none", f.get(5).Labels)
	}
}
