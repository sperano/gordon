package lifecycle

import (
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/worker"
)

// newTaskCmdKey is the command key of the create-task actions here.
const newTaskCmdKey = "web-new-1"

// newTaskMarkLine is the last line of the created task's description.
const newTaskMarkLine = "<p><code>gordon:task=3/" + newTaskCmdKey + "</code></p>"

// newTaskAction is a create-task in project 3 titled title.
func newTaskAction(t *testing.T, title string) action.Action {
	t.Helper()
	raw, err := json.Marshal(route.SubtaskSpec{Title: title, Description: "<p>Do it.</p>"})
	if err != nil {
		t.Fatal(err)
	}
	a := action.New(action.CreateTask, action.VikunjaProject(3), newTaskCmdKey)
	a.Detail = string(raw)
	return a
}

// TestCreateTask: the task is created in the project, described with
// its mark last, unassigned and unrelated; a second run creates none.
func TestCreateTask(t *testing.T) {
	f := pushFake(t)
	ex := executor(f, nil)
	a := newTaskAction(t, "Fix the parser")
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v, want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	tasks := pushTasks(f)
	if len(tasks) != 1 || tasks[0].Title != "Fix the parser" || tasks[0].Description != "<p>Do it.</p>\n"+newTaskMarkLine ||
		len(tasks[0].Assignees) != 0 || len(tasks[0].RelatedTasks) != 0 {
		t.Fatalf("tasks %+v, want the one task, unassigned and unrelated", tasks)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(pushTasks(f)) != 1 {
		t.Fatalf("second Execute: %v, %d tasks, want no other", err, len(pushTasks(f)))
	}
}

// TestCreateTaskRecoversALostCreate: a create whose answer was lost is
// found by its mark, so the retry creates nothing.
func TestCreateTaskRecoversALostCreate(t *testing.T) {
	f := pushFake(t)
	ex := executor(f, nil)
	a := newTaskAction(t, "Fix")
	f.failNext["PUT "+`^/projects/(\d+)/tasks$`] = true
	if err := ex.Execute(ctx, a); !worker.IsAmbiguous(err) {
		t.Fatalf("lost create: %v, want an ambiguous error", err)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(pushTasks(f)) != 1 {
		t.Fatalf("retry: %v, %d tasks, want the one", err, len(pushTasks(f)))
	}
}

// TestCreateTaskFindsOnlyGordonsMarkedTask: another author's task with
// the mark, or Gordon's with a subtask's or another key's mark, is not
// the task; a done one with the mark is.
func TestCreateTaskFindsOnlyGordonsMarkedTask(t *testing.T) {
	f := pushFake(t)
	f.put(Task{ID: 20, ProjectID: 3, Title: "Fix", Description: newTaskMarkLine, CreatedBy: User{Username: "mallory"}})
	f.put(Task{ID: 21, ProjectID: 3, Title: "Fix", Description: "<p><code>gordon:subtask=3/" + newTaskCmdKey + "</code></p>",
		CreatedBy: User{Username: gordon}})
	f.put(Task{ID: 22, ProjectID: 3, Title: "Fix", Description: "<p><code>gordon:task=3/" + newTaskCmdKey + "0</code></p>",
		CreatedBy: User{Username: gordon}})
	ex := executor(f, nil)
	if err := ex.Execute(ctx, newTaskAction(t, "Fix")); err != nil {
		t.Fatal(err)
	}
	if n := len(pushTasks(f)); n != 4 {
		t.Fatalf("%d tasks, want a new one besides the three", n)
	}
	f2 := pushFake(t)
	f2.put(Task{ID: 23, ProjectID: 3, Title: "Fix", Description: newTaskMarkLine, CreatedBy: User{Username: gordon}, Done: true})
	if err := executor(f2, nil).Execute(ctx, newTaskAction(t, "Fix")); err != nil {
		t.Fatal(err)
	}
	if n := len(pushTasks(f2)); n != 1 {
		t.Fatalf("%d tasks, want the done one only", n)
	}
}

func TestCreateTaskRefusesMalformed(t *testing.T) {
	f := pushFake(t)
	ex := executor(f, nil)
	untitled := newTaskAction(t, " ")
	noKey := newTaskAction(t, "Fix")
	noKey.Value = ""
	garbled := newTaskAction(t, "Fix")
	garbled.Detail = "{"
	onTask := newTaskAction(t, "Fix")
	onTask.Target = action.VikunjaTask(5)
	for name, a := range map[string]action.Action{"untitled": untitled, "no key": noKey, "garbled": garbled, "task target": onTask} {
		if err := ex.Execute(ctx, a); !worker.IsPermanent(err) {
			t.Errorf("%s: %v, want permanent", name, err)
		}
	}
	if len(pushTasks(f)) != 0 || len(f.writes) != 0 {
		t.Errorf("writes %v, want none", f.writes)
	}
}

func TestTaskMark(t *testing.T) {
	if got := TaskMark(3, "web-x"); got != "gordon:task=3/web-x" {
		t.Errorf("mark %q", got)
	}
}
