package lifecycle

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/worker"
)

// subtaskKey is the command key of the create-subtask actions here.
const subtaskKey = "mcp-create_subtask-r1"

// subtaskAction is a create-subtask of task 5 titled title.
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

// subtaskMarkLine is the last line of the subtask's description.
const subtaskMarkLine = "<p><code>gordon:subtask=5/" + subtaskKey + "</code></p>"

func subtaskFake(t *testing.T) *fakeVikunja {
	f := pushFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Title: "parent"})
	return f
}

// created are the tasks of project 3 but the parent.
func created(f *fakeVikunja) []Task {
	return slices.DeleteFunc(pushTasks(f), func(t Task) bool { return t.ID == 5 })
}

// TestCreateSubtask: the subtask is created in the parent's project,
// described with its mark last, then related as the parent's subtask.
func TestCreateSubtask(t *testing.T) {
	f := subtaskFake(t)
	ex := executor(f, nil)
	a := subtaskAction(t, "Split the parser")
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v, want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	tasks := created(f)
	if len(tasks) != 1 || tasks[0].Title != "Split the parser" || tasks[0].Description != "<p>Do it.</p>\n"+subtaskMarkLine ||
		len(tasks[0].Assignees) != 0 {
		t.Fatalf("tasks %+v, want the one subtask, unassigned", tasks)
	}
	if subs := f.get(5).RelatedTasks[relationSubtask]; len(subs) != 1 || subs[0].ID != tasks[0].ID {
		t.Fatalf("parent's subtasks %+v, want %d", subs, tasks[0].ID)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(created(f)) != 1 {
		t.Fatalf("second Execute: %v, %d tasks, want no other", err, len(created(f)))
	}
	if len(f.searches) == 0 || slices.ContainsFunc(f.searches, func(s string) bool { return s != "Split the parser" }) {
		t.Errorf("searches %q, want the title every time", f.searches)
	}
}

// TestCreateSubtaskRecoversALostCreate: a create whose answer was lost is
// found by its mark; the retry creates nothing and only relates it.
func TestCreateSubtaskRecoversALostCreate(t *testing.T) {
	f := subtaskFake(t)
	ex := executor(f, nil)
	a := subtaskAction(t, "Split")
	f.failNext["PUT "+`^/projects/(\d+)/tasks$`] = true
	if err := ex.Execute(ctx, a); !worker.IsAmbiguous(err) {
		t.Fatalf("lost create: %v, want an ambiguous error", err)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v, want created but not related", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	tasks := created(f)
	if len(tasks) != 1 {
		t.Fatalf("tasks %+v, want one", tasks)
	}
	if subs := f.get(5).RelatedTasks[relationSubtask]; len(subs) != 1 || subs[0].ID != tasks[0].ID {
		t.Fatalf("parent's subtasks %+v, want %d", subs, tasks[0].ID)
	}
}

// TestCreateSubtaskFindsOnlyGordonsMarkedTask: a task with the title but
// another author, or Gordon's with another mark (one whose key the
// action's key only starts, or the action's mark quoted above another
// last line), is not the subtask; a done one with the mark is.
func TestCreateSubtaskFindsOnlyGordonsMarkedTask(t *testing.T) {
	f := subtaskFake(t)
	f.put(Task{ID: 20, ProjectID: 3, Title: "Split", Description: subtaskMarkLine, CreatedBy: User{Username: "mallory"}})
	f.put(Task{ID: 21, ProjectID: 3, Title: "Split", Description: "<p><code>gordon:subtask=5/other</code></p>",
		CreatedBy: User{Username: gordon}})
	f.put(Task{ID: 23, ProjectID: 3, Title: "Split", Description: "<p><code>gordon:subtask=5/" + subtaskKey + "0</code></p>",
		CreatedBy: User{Username: gordon}})
	f.put(Task{ID: 24, ProjectID: 3, Title: "Split", Description: subtaskMarkLine + "\n<p><code>gordon:subtask=5/other</code></p>",
		CreatedBy: User{Username: gordon}})
	ex := executor(f, nil)
	if err := ex.Execute(ctx, subtaskAction(t, "Split")); err != nil {
		t.Fatal(err)
	}
	tasks := created(f)
	if len(tasks) != 5 {
		t.Fatalf("%d tasks, want a new one besides the four", len(tasks))
	}
	if subs := f.get(5).RelatedTasks[relationSubtask]; len(subs) != 1 || subs[0].ID <= 24 {
		t.Fatalf("parent's subtasks %+v, want only the new task", subs)
	}
	f2 := subtaskFake(t)
	f2.put(Task{ID: 22, ProjectID: 3, Title: "Split", Description: subtaskMarkLine, CreatedBy: User{Username: gordon}, Done: true})
	ex2 := executor(f2, nil)
	if err := ex2.Execute(ctx, subtaskAction(t, "Split")); err != nil {
		t.Fatal(err)
	}
	if n := len(created(f2)); n != 1 {
		t.Fatalf("%d tasks, want the done one only", n)
	}
	if subs := f2.get(5).RelatedTasks[relationSubtask]; len(subs) != 1 || subs[0].ID != 22 {
		t.Fatalf("parent's subtasks %+v, want 22", subs)
	}
}

// TestCreateSubtaskLostRelationIsRetried: a relation whose answer was lost
// is found on the parent.
func TestCreateSubtaskLostRelationIsRetried(t *testing.T) {
	f := subtaskFake(t)
	ex := executor(f, nil)
	a := subtaskAction(t, "Split")
	f.failNext["PUT "+`^/tasks/(\d+)/relations$`] = true
	if err := ex.Execute(ctx, a); err == nil {
		t.Fatal("lost relation: want an error")
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
}

func TestCreateSubtaskRefusesMalformed(t *testing.T) {
	f := subtaskFake(t)
	ex := executor(f, nil)
	untitled := subtaskAction(t, " ")
	noKey := subtaskAction(t, "Split")
	noKey.Value = ""
	garbled := subtaskAction(t, "Split")
	garbled.Detail = "{"
	project := subtaskAction(t, "Split")
	project.Target = action.VikunjaProject(3)
	for name, a := range map[string]action.Action{"untitled": untitled, "no key": noKey, "garbled": garbled, "project target": project} {
		err := ex.Execute(ctx, a)
		if !worker.IsPermanent(err) {
			t.Errorf("%s: %v, want permanent", name, err)
		}
	}
	if len(created(f)) != 0 || len(f.writes) != 0 {
		t.Errorf("writes %v, want none", f.writes)
	}
}

func TestSubtaskMark(t *testing.T) {
	if got := SubtaskMark(5, "mcp-x"); got != "gordon:subtask=5/mcp-x" {
		t.Errorf("mark %q", got)
	}
	if !strings.HasSuffix((subtaskPlan{mark: SubtaskMark(5, "a&b")}).description(), "<code>gordon:subtask=5/a&amp;b</code></p>") {
		t.Error("mark not escaped in the description")
	}
}
