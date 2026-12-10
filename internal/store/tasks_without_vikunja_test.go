package store_test

import (
	"errors"
	"slices"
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

// vikunjaTask inserts a task mirroring Vikunja task vikunja and returns
// its Gordon id.
func vikunjaTask(t *testing.T, dbURL string, vikunja int64, title, status string) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (vikunja_id, project, title, status, mode)
		VALUES ($1, 'gordon', $2, $3, 'do') RETURNING id`, []any{vikunja, title, status}, &id)
	return id
}

// TestMigrateTasksWithoutVikunjaAfterProjectMarks: a database migrated
// through 0022 applies 0023 on top, keeping its rows' Vikunja ids, and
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
	before := vikunjaTask(t, dbURL, 42, "Imported", "backlog")
	latest := store.LatestVersions()
	if n, err := s.Migrate(ctx); n != latest.V2-projectMarksV2Version || err != nil {
		t.Fatalf("Migrate = %d, %v; want the %d v2 migrations after 0022", n, err, latest.V2-projectMarksV2Version)
	}
	if row, err := s.TaskByID(ctx, before); err != nil || row.VikunjaID != 42 {
		t.Fatalf("TaskByID(imported) = %+v, %v; want Vikunja id 42", row, err)
	}
	first, second := gordonOnly(t, dbURL, "First", "backlog"), gordonOnly(t, dbURL, "Second", "backlog")
	for _, id := range []int64{first, second} {
		if row, err := s.TaskByID(ctx, id); err != nil || row.VikunjaID != store.NoVikunjaID {
			t.Fatalf("TaskByID(%d) = %+v, %v; want no Vikunja id", id, row, err)
		}
	}
}

// TestGordonOnlyTaskReads: TaskView, TaskRelationsOf and TaskTranscript
// show a task without a Vikunja task with Vikunja id 0, and the reads
// keyed by Vikunja ids
// (the task sync's open tasks, the scheduler's waiting parents) leave it
// out instead of failing on its NULL.
func TestGordonOnlyTaskReads(t *testing.T) {
	s, dbURL := storetest.Open(t)
	parent := gordonOnly(t, dbURL, "Parent", "running")
	child := vikunjaTask(t, dbURL, 7, "Child", "backlog")
	storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id) VALUES ($1, 'parent', $2)`,
		child, parent)

	v, err := s.TaskView(ctx, parent)
	if err != nil || v.Row.VikunjaID != store.NoVikunjaID || v.Row.Title != "Parent" {
		t.Fatalf("TaskView = %+v, %v; want Parent without a Vikunja id", v, err)
	}
	rel, err := s.TaskRelationsOf(ctx, child)
	if err != nil || len(rel) != 1 || rel[0].ID != parent || rel[0].Row.VikunjaID != store.NoVikunjaID {
		t.Fatalf("TaskRelationsOf(child) = %+v, %v; want the parent without a Vikunja id", rel, err)
	}
	vikunja, entries, err := s.TaskTranscript(ctx, parent, 0, 10)
	if err != nil || vikunja != store.NoVikunjaID || len(entries) != 0 {
		t.Fatalf("TaskTranscript = %d, %v, %v; want no Vikunja id and no entries", vikunja, entries, err)
	}
	if open, err := s.OpenTasks(ctx); err != nil || !slices.Equal(open, []int64{7}) {
		t.Fatalf("OpenTasks = %v, %v; want [7]", open, err)
	}
	if got, err := s.WaitingParents(ctx, "gordon", 10); err != nil || len(got) != 0 {
		t.Fatalf("WaitingParents = %v, %v; want none", got, err)
	}
	if _, err := s.TaskByID(ctx, parent+child+1); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("TaskByID(missing) = %v, want ErrNoTask", err)
	}
}

// TestSubtaskEventsWithoutVikunja: a subtask's change on a parent without
// a Vikunja task writes nothing (its transcript is keyed by the Vikunja
// id) instead of failing the write that fired it; a subtask without a
// Vikunja task changing under a Vikunja parent is recorded with an empty
// ref.
func TestSubtaskEventsWithoutVikunja(t *testing.T) {
	_, dbURL := storetest.Open(t)
	orphanParent := gordonOnly(t, dbURL, "Gordon parent", "running")
	vikunjaChild := vikunjaTask(t, dbURL, 8, "Vikunja child", "backlog")
	storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id) VALUES ($1, 'parent', $2)`,
		vikunjaChild, orphanParent)
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'done' WHERE id = $1`, vikunjaChild)

	vikunjaParent := vikunjaTask(t, dbURL, 9, "Vikunja parent", "running")
	gordonChild := gordonOnly(t, dbURL, "Gordon child", "backlog")
	storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id) VALUES ($1, 'parent', $2)`,
		gordonChild, vikunjaParent)
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'running' WHERE id = $1`, gordonChild)

	var events []string
	storetest.QueryRow(t, dbURL, `SELECT coalesce(array_agg(vikunja_id || ':' || detail || ':' || ref || ':' || body
		ORDER BY id), '{}') FROM transcript_entries WHERE kind = 'subtask_event'`, nil, &events)
	want := []string{"9:added::Gordon child", "9:running::Gordon child"}
	if !slices.Equal(events, want) {
		t.Fatalf("subtask events = %q, want %q", events, want)
	}
}
