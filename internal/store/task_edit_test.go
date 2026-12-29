package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// seedEdit queues an edit-task action of target keyed by command cmd in
// state, its detail the edit's, and returns its key.
func seedEdit(t *testing.T, dbURL, target, cmd, state string, e route.TaskEdit) string {
	t.Helper()
	key := seedAction(t, dbURL, action.EditTask, target, cmd, state, "")
	storetest.Exec(t, dbURL, `UPDATE actions SET detail = $2 WHERE key = $1`, key, marshalEdit(t, e))
	return key
}

func marshalEdit(t *testing.T, e route.TaskEdit) string {
	t.Helper()
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// editedRow is what an edit writes of a task's row.
type editedRow struct {
	Title, Description, Format, Effort, Priority string
}

func editedRowOf(t *testing.T, dbURL string, id int64) editedRow {
	t.Helper()
	var r editedRow
	storetest.QueryRow(t, dbURL, `SELECT title, coalesce(description, ''), description_format, coalesce(effort, ''),
		coalesce(priority, '') FROM tasks WHERE id = $1`, []any{id}, &r.Title, &r.Description, &r.Format, &r.Effort,
		&r.Priority)
	return r
}

// TestEditTask: the worker writes only the fields an edit sets, a
// priority a create gave included; a description edit is recorded as
// its editor's, once however often it is written; "" clears the effort
// and gives the priority normal (an edit queued before every task had
// one); TaskEdited reads each write back.
func TestEditTask(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := workerStore(t, owner, dbURL)
	id, _, err := owner.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "task:edit", Row: store.TaskRow{
		Project: "gordon", Title: "Old", Effort: "high", Priority: store.PriorityHigh}})
	if err != nil {
		t.Fatal(err)
	}
	if got := editedRowOf(t, dbURL, id); got.Priority != "high" {
		t.Fatalf("created priority %q, want high", got.Priority)
	}
	target := string(action.Task(id))
	steps := []struct {
		edit route.TaskEdit
		want editedRow
	}{
		{route.TaskEdit{Priority: ptr("urgent"), By: "claude-opus"}, editedRow{"Old", "", "html", "high", "urgent"}},
		{route.TaskEdit{Title: ptr("New"), Description: ptr("<p>d</p>"), By: "workstation-claude"},
			editedRow{"New", "<p>d</p>", "html", "high", "urgent"}},
		{route.TaskEdit{Effort: ptr(""), Priority: ptr(""), By: "claude-opus"}, editedRow{"New", "<p>d</p>", "html", "", "normal"}},
	}
	for i, s := range steps {
		key := seedEdit(t, dbURL, target, fmt.Sprintf("c%d", i), store.ActionRunning, s.edit)
		for range 2 {
			if err := worker.EditTask(ctx, target, key, id, s.edit); err != nil {
				t.Fatalf("step %d: EditTask = %v", i, err)
			}
		}
		if got := editedRowOf(t, dbURL, id); got != s.want {
			t.Fatalf("step %d: row %+v, want %+v", i, got, s.want)
		}
		if applied, err := worker.TaskEdited(ctx, target, key, id, s.edit); err != nil || !applied {
			t.Fatalf("step %d: TaskEdited = %v, %v; want applied", i, applied, err)
		}
		storetest.Exec(t, dbURL, `UPDATE actions SET state = 'done' WHERE key = $1`, key)
	}
	if edits := descriptionEdits(t, dbURL, id); !reflect.DeepEqual(edits, [][2]string{{"workstation-claude", "<p>d</p>"}}) {
		t.Fatalf("description edits %v, want workstation-claude's one", edits)
	}
	got, err := worker.TaskPriorities(ctx, []int64{id})
	if err != nil || !reflect.DeepEqual(got, map[int64]store.TaskPriority{id: store.PriorityNormal}) {
		t.Fatalf("TaskPriorities = %v, %v; want %d normal", got, err, id)
	}
}

// TestEditTaskNotApplied: TaskEdited reports a field the row does not
// hold as not applied.
func TestEditTaskNotApplied(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := newGordon(t, s, "task:edit-not")
	target := string(action.Task(id))
	e := route.TaskEdit{Title: ptr("New"), By: "claude-opus"}
	key := seedEdit(t, dbURL, target, "c1", store.ActionRunning, e)
	if applied, err := s.TaskEdited(ctx, target, key, id, e); err != nil || applied {
		t.Fatalf("TaskEdited before the write = %v, %v; want not applied", applied, err)
	}
	d := route.TaskEdit{Description: ptr("<p>d</p>"), By: "claude-opus"}
	storetest.Exec(t, dbURL, `UPDATE tasks SET description = '<p>d</p>', description_format = 'markdown' WHERE id = $1`, id)
	dkey := seedEdit(t, dbURL, target, "c2", store.ActionRunning, d)
	if applied, err := s.TaskEdited(ctx, target, dkey, id, d); err != nil || applied {
		t.Fatalf("TaskEdited of a Markdown description = %v, %v; want not applied (the edit writes HTML)", applied, err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET priority = 'low', effort = 'low' WHERE id = $1`, id)
	for i, e := range []route.TaskEdit{
		{Priority: ptr("urgent"), By: "claude-opus"},
		{Effort: ptr("high"), By: "claude-opus"},
	} {
		k := seedEdit(t, dbURL, target, fmt.Sprintf("c%d", i+3), store.ActionRunning, e)
		if applied, err := s.TaskEdited(ctx, target, k, id, e); err != nil || applied {
			t.Fatalf("TaskEdited %+v of a row holding low = %v, %v; want not applied", e, applied, err)
		}
	}
}

// TestEditTaskSuperseded: a field an edit queued later sets too is left
// to it, the edit's other fields written; a later edit that failed or
// was cancelled supersedes nothing; one already done keeps what it wrote.
func TestEditTaskSuperseded(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := newGordon(t, s, "task:edit-later")
	target := string(action.Task(id))
	first := route.TaskEdit{Title: ptr("First"), Priority: ptr("low"), By: "claude-opus"}
	key := seedEdit(t, dbURL, target, "c1", store.ActionRunning, first)
	later := seedEdit(t, dbURL, target, "c2", store.ActionPending, route.TaskEdit{Priority: ptr("urgent"), By: "claude-opus"})
	if err := s.EditTask(ctx, target, key, id, first); err != nil {
		t.Fatal(err)
	}
	if got := editedRowOf(t, dbURL, id); got.Title != "First" || got.Priority != "normal" {
		t.Fatalf("row %+v, want the title written and the priority left to the later edit", got)
	}
	if applied, err := s.TaskEdited(ctx, target, key, id, first); err != nil || !applied {
		t.Fatalf("TaskEdited = %v, %v; want applied (its priority is the later edit's)", applied, err)
	}
	for _, c := range []struct{ state, lastError string }{{"failed", ""}, {"done", "cancelled: task archived"}} {
		storetest.Exec(t, dbURL, `UPDATE actions SET state = $2, last_error = $3 WHERE key = $1`, later, c.state, c.lastError)
		if err := s.EditTask(ctx, target, key, id, first); err != nil {
			t.Fatal(err)
		}
		if got := editedRowOf(t, dbURL, id); got.Priority != "low" {
			t.Fatalf("later edit %s: priority %q, want low", c.state, got.Priority)
		}
		storetest.Exec(t, dbURL, `UPDATE tasks SET priority = NULL WHERE id = $1`, id)
	}
	storetest.Exec(t, dbURL, `UPDATE actions SET state = 'done', last_error = '' WHERE key = $1`, later)
	storetest.Exec(t, dbURL, `UPDATE tasks SET title = 'Other', priority = 'urgent' WHERE id = $1`, id)
	if err := s.EditTask(ctx, target, key, id, first); err != nil {
		t.Fatal(err)
	}
	if got := editedRowOf(t, dbURL, id); got.Title != "First" || got.Priority != "urgent" {
		t.Fatalf("later edit done: row %+v, want the title rewritten and the later edit's urgent priority kept", got)
	}
}

// TestEditTaskLeavesArchivedAndMissing: an archived task is left as it
// is; a task without a row has nothing written and reads ErrNoTaskRow.
func TestEditTaskLeavesArchivedAndMissing(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := newGordon(t, s, "task:edit-archived")
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE id = $1`, id)
	target := string(action.Task(id))
	e := route.TaskEdit{Title: ptr("New"), By: "claude-opus"}
	key := seedEdit(t, dbURL, target, "c1", store.ActionRunning, e)
	if err := s.EditTask(ctx, target, key, id, e); err != nil {
		t.Fatal(err)
	}
	if got := editedRowOf(t, dbURL, id); got.Title != "G task:edit-archived" {
		t.Fatalf("archived task's title %q, want unchanged", got.Title)
	}
	if err := s.EditTask(ctx, "task/999", "k", 999, e); err != nil {
		t.Errorf("EditTask without a row = %v, want nothing written", err)
	}
	if _, err := s.TaskEdited(ctx, "task/999", "k", 999, e); !errors.Is(err, store.ErrNoTaskRow) {
		t.Errorf("TaskEdited without a row = %v, want ErrNoTaskRow", err)
	}
}

// TestTaskPriorities: the priority of every task with a row, by Gordon
// id: a new task's normal, the legacy medium read as normal; a task with
// no row is absent.
func TestTaskPriorities(t *testing.T) {
	s, dbURL := storetest.Open(t)
	a, b, c := newGordon(t, s, "task:p1"), newGordon(t, s, "task:p2"), newGordon(t, s, "task:p3")
	storetest.Exec(t, dbURL, `UPDATE tasks SET priority = 'medium' WHERE id = $1`, a)
	storetest.Exec(t, dbURL, `UPDATE tasks SET priority = 'urgent' WHERE id = $1`, b)
	got, err := s.TaskPriorities(ctx, []int64{a, b, c, 999})
	want := map[int64]store.TaskPriority{a: store.PriorityNormal, b: store.PriorityUrgent, c: store.PriorityNormal}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("TaskPriorities = %v, %v; want %v", got, err, want)
	}
}

// TestPrioritiesAreTheCommands: the command's priorities are the
// store's, in order.
func TestPrioritiesAreTheCommands(t *testing.T) {
	var names []string
	for _, p := range store.Priorities {
		names = append(names, string(p))
	}
	if !slices.Equal(names, event.TaskPriorities) {
		t.Errorf("store priorities %v, command's %v", names, event.TaskPriorities)
	}
}
