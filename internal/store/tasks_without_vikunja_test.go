package store_test

import (
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// projectMarksV2Version is v2 0022_project_marks, the last migration
// before tasks may have no Vikunja task.
const projectMarksV2Version = 22

// gordonOnly inserts a task without a Vikunja task and returns its
// Gordon id.
func gordonOnly(t *testing.T, dbURL, title, status string) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, status, mode)
		VALUES ('gordon', $1, $2, 'do') RETURNING id`, []any{title, status}, &id)
	return id
}

// importedTask inserts a task imported from Vikunja task vikunja, its Gordon id
// the same (so the later re-key leaves it as it is), and returns that id.
func importedTask(t *testing.T, dbURL string, vikunja int64, title, status string) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (id, vikunja_id, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES ($1, $1, 'gordon', $2, $3, 'do') RETURNING id`, []any{vikunja, title, status}, &id)
	return id
}

// keyedTask inserts a task of task key key and returns its Gordon id.
func keyedTask(t *testing.T, dbURL string, key int64, title, status string) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (id, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES ($1, 'gordon', $2, $3, 'do') RETURNING id`, []any{key, title, status}, &id)
	return id
}

// TestMigrateTasksWithoutVikunjaAfterProjectMarks: a database migrated
// through 0022 applies 0023 on top, keeping its rows' keys, and
// then takes a task without one; a second such task does not conflict
// with the first on the unique Vikunja id.
func TestMigrateTasksWithoutVikunjaAfterProjectMarks(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, projectMarksV2Version); err != nil {
		t.Fatal(err)
	}
	before := importedTask(t, dbURL, 42, "Imported", "backlog")
	latest := store.LatestVersions()
	if n, err := s.Migrate(ctx); n != latest.V2-projectMarksV2Version || err != nil {
		t.Fatalf("Migrate = %d, %v; want the %d v2 migrations after 0022", n, err, latest.V2-projectMarksV2Version)
	}
	if row, err := s.TaskByID(ctx, before); err != nil || row.Key != 42 {
		t.Fatalf("TaskByID(imported) = %+v, %v; want key 42", row, err)
	}
	first, second := gordonOnly(t, dbURL, "First", "backlog"), gordonOnly(t, dbURL, "Second", "backlog")
	for _, id := range []int64{first, second} {
		if row, err := s.TaskByID(ctx, id); err != nil || row.Key != id {
			t.Fatalf("TaskByID(%d) = %+v, %v; want key %[1]d", id, row, err)
		}
	}
}

// TestGordonOnlyTaskReads: TaskView, TaskRelationsOf and TaskTranscript
// show a task keyed by its Gordon id (its transcript holds its
// subtask's event), and the scheduler's waiting parents name it by its
// key.
func TestGordonOnlyTaskReads(t *testing.T) {
	s, dbURL := storetest.Open(t)
	parent := gordonOnly(t, dbURL, "Parent", "running")
	child := keyedTask(t, dbURL, 7, "Child", "backlog")
	storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id) VALUES ($1, 'parent', $2)`,
		child, parent)

	v, err := s.TaskView(ctx, parent)
	if err != nil || v.Row.Key != parent || v.Row.Title != "Parent" {
		t.Fatalf("TaskView = %+v, %v; want Parent keyed %d", v, err, parent)
	}
	rel, err := s.TaskRelationsOf(ctx, child)
	if err != nil || len(rel) != 1 || rel[0].ID != parent || rel[0].Row.Key != parent {
		t.Fatalf("TaskRelationsOf(child) = %+v, %v; want the parent keyed by its Gordon id", rel, err)
	}
	entries, err := s.TaskTranscript(ctx, parent, 0, 10)
	if err != nil || len(entries) != 1 || entries[0].Ref != "7" {
		t.Fatalf("TaskTranscript = %v, %v; want child 7's event", entries, err)
	}
	if got, err := s.WaitingParents(ctx, "gordon", 10); err != nil || !slices.Equal(got, []int64{parent}) {
		t.Fatalf("WaitingParents = %v, %v; want [%d]", got, err, parent)
	}
	if _, err := s.TaskByID(ctx, parent+child+1); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("TaskByID(missing) = %v, want ErrNoTask", err)
	}
}

// TestSubtaskEventsWithoutVikunja: a subtask's change is recorded on its
// parent's transcript by the parent's task key, a Gordon-only parent's
// its Gordon id, and refers to the subtask by its task key.
func TestSubtaskEventsWithoutVikunja(t *testing.T) {
	_, dbURL := storetest.Open(t)
	orphanParent := gordonOnly(t, dbURL, "Gordon parent", "running")
	vikunjaChild := keyedTask(t, dbURL, 8, "Vikunja child", "backlog")
	storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id) VALUES ($1, 'parent', $2)`,
		vikunjaChild, orphanParent)
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'done' WHERE id = $1`, vikunjaChild)

	vikunjaParent := keyedTask(t, dbURL, 9, "Vikunja parent", "running")
	gordonChild := gordonOnly(t, dbURL, "Gordon child", "backlog")
	storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id) VALUES ($1, 'parent', $2)`,
		gordonChild, vikunjaParent)
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'running' WHERE id = $1`, gordonChild)

	var events []string
	storetest.QueryRow(t, dbURL, `SELECT coalesce(array_agg(vikunja_id || ':' || detail || ':' || ref || ':' || body
		ORDER BY id), '{}') FROM transcript_entries WHERE kind = 'subtask_event'`, nil, &events)
	op, gc := strconv.FormatInt(orphanParent, 10), strconv.FormatInt(gordonChild, 10)
	want := []string{op + ":added:8:Vikunja child", op + ":done:8:Vikunja child", "9:added:" + gc + ":Gordon child",
		"9:running:" + gc + ":Gordon child"}
	if !slices.Equal(events, want) {
		t.Fatalf("subtask events = %q, want %q", events, want)
	}
}
