package taskflag

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// editCall is one call of fakeEdits: its target, key, task and edit.
type editCall struct {
	target, key string
	id          int64
	edit        route.TaskEdit
}

// fakeEdits records each edit write and read, answering applied and err.
type fakeEdits struct {
	writes, reads []editCall
	applied       bool
	err, readErr  error
}

func (f *fakeEdits) EditTask(_ context.Context, target, key string, id int64, e route.TaskEdit) error {
	f.writes = append(f.writes, editCall{target, key, id, e})
	return f.err
}

func (f *fakeEdits) TaskEdited(_ context.Context, target, key string, id int64, e route.TaskEdit) (bool, error) {
	f.reads = append(f.reads, editCall{target, key, id, e})
	return f.applied, f.readErr
}

// editOf is the edit-task action of task 7 whose detail is detail.
func editOf(detail string) action.Action {
	return action.Action{Key: "edit-task:task/7:edit:mcp-edit_task-r1", Kind: action.EditTask, Target: "task/7",
		Value: "edit", Detail: detail}
}

// TestTaskEditorWrites: Execute writes the action's edit on its task,
// under its target and key; Recover reads it back.
func TestTaskEditorWrites(t *testing.T) {
	f := &fakeEdits{applied: true}
	a := editOf(`{"title":"New","priority":"","by":"claude-opus"}`)
	if err := (TaskEditor{Store: f}).Execute(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	title, none := "New", ""
	want := []editCall{{"task/7", a.Key, 7, route.TaskEdit{Title: &title, Priority: &none, By: "claude-opus"}}}
	if !reflect.DeepEqual(f.writes, want) {
		t.Fatalf("writes %+v, want %+v", f.writes, want)
	}
	applied, err := (TaskEditor{Store: f}).Recover(context.Background(), a)
	if err != nil || !applied || !reflect.DeepEqual(f.reads, want) {
		t.Fatalf("Recover = %v, %v reading %+v; want applied reading %+v", applied, err, f.reads, want)
	}
}

// TestTaskEditorRecover: an edit not yet written is not applied, one on
// a task without a row is (nothing to write), and a failed read fails.
func TestTaskEditorRecover(t *testing.T) {
	boom := errors.New("boom")
	a := editOf(`{"title":"New","by":"claude-opus"}`)
	for _, c := range []struct {
		name    string
		f       *fakeEdits
		applied bool
		err     error
	}{
		{"not written", &fakeEdits{}, false, nil},
		{"no row", &fakeEdits{readErr: store.ErrNoTaskRow}, true, nil},
		{"read fails", &fakeEdits{readErr: boom}, false, boom},
	} {
		t.Run(c.name, func(t *testing.T) {
			applied, err := (TaskEditor{Store: c.f}).Recover(context.Background(), a)
			if applied != c.applied || !errors.Is(err, c.err) {
				t.Errorf("Recover = %v, %v; want %v, %v", applied, err, c.applied, c.err)
			}
		})
	}
}

// TestTaskEditorMalformed: an action that is no edit of a task, or
// whose detail is no edit or changes nothing, fails for good, writing
// nothing; a failed write is retried.
func TestTaskEditorMalformed(t *testing.T) {
	for _, a := range []action.Action{
		{Kind: action.SetMode, Target: "task/7", Detail: `{"title":"T"}`},
		{Kind: action.EditTask, Target: "project/7", Detail: `{"title":"T"}`},
		{Kind: action.EditTask, Target: "task/x", Detail: `{"title":"T"}`},
		{Kind: action.EditTask, Target: "task/7", Detail: `not json`},
		{Kind: action.EditTask, Target: "task/7", Detail: `{"by":"claude-opus"}`},
	} {
		f := &fakeEdits{}
		if err := (TaskEditor{Store: f}).Execute(context.Background(), a); !outcome.IsPermanent(err) || len(f.writes) != 0 {
			t.Errorf("%+v: Execute = %v writing %+v, want a permanent failure writing nothing", a, err, f.writes)
		}
		if _, err := (TaskEditor{Store: f}).Recover(context.Background(), a); !outcome.IsPermanent(err) {
			t.Errorf("%+v: Recover = %v, want a permanent failure", a, err)
		}
	}
	boom := errors.New("boom")
	err := (TaskEditor{Store: &fakeEdits{err: boom}}).Execute(context.Background(), editOf(`{"title":"T"}`))
	if !errors.Is(err, boom) || outcome.IsPermanent(err) {
		t.Errorf("failed write = %v, want boom, retried", err)
	}
}
