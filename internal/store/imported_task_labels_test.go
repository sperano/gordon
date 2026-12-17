package store_test

import (
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// importedTaskLabels is the migration copying an imported task's labels
// from its import snapshot.
const importedTaskLabels = "202612130424_imported_task_labels.sql"

// keyedLabel is a label row read back by its task's Vikunja id.
type keyedLabel struct {
	Task      int64
	Title     string
	CreatedBy string
}

// seedImportedTask inserts the row of Vikunja task id and its import
// record with snapshot.
func seedImportedTask(t *testing.T, dbURL string, id int64, snapshot string) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO tasks (vikunja_id, project, title, status, mode)
		VALUES ($1, 'gordon', 'T', 'backlog', 'do')`, id)
	storetest.Exec(t, dbURL, `INSERT INTO vikunja_imports (vikunja_id, task_id, vikunja_project_id, snapshot)
		SELECT $1, id, $2, $3::jsonb FROM tasks WHERE vikunja_id = $1`, id, int64(importProject), snapshot)
}

// TestImportedTaskLabelsMigration: the migration copies each imported
// task's labels from its snapshot, with the creator each counts as
// created by ("" for none); a title carried twice keeps the label of the
// lowest Vikunja label id, a label without a title is skipped, a null or
// absent labels array copies nothing, and a task already carrying labels
// keeps them as they are. Every import is marked copied but one with a
// title carried by two creators, which the next import settles.
func TestImportedTaskLabelsMigration(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, importedTaskLabels); err != nil {
		t.Fatal(err)
	}
	seedImportedTask(t, dbURL, 301, `{"id":301,"labels":[
		{"id":5,"title":"local","created_by":{"username":"eric"}},
		{"id":4,"title":"dup","created_by":{"username":"later"}},
		{"id":3,"title":"dup","created_by":{"username":"first"}},
		{"id":6,"title":"no creator"},
		{"id":7,"created_by":{"username":"eric"}},
		{"id":8,"title":"","created_by":{"username":"eric"}}]}`)
	seedImportedTask(t, dbURL, 302, `{"id":302,"labels":null}`)
	seedImportedTask(t, dbURL, 303, `{"id":303}`)
	seedImportedTask(t, dbURL, 304, `{"id":304,"labels":[{"id":1,"title":"new","created_by":{"username":"eric"}}]}`)
	storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title, created_by)
		SELECT id, 'kept', 'owner' FROM tasks WHERE vikunja_id = 304`)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `SELECT t.vikunja_id, l.title, l.created_by
		FROM task_labels l JOIN tasks t ON t.id = l.task_id ORDER BY t.vikunja_id, l.title`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowToStructByPos[keyedLabel])
	if err != nil {
		t.Fatal(err)
	}
	want := []keyedLabel{{301, "dup", "first"}, {301, "local", "eric"}, {301, "no creator", ""}, {304, "kept", "owner"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("labels %+v, want %+v", got, want)
	}
	marks, err := conn.Query(ctx, `SELECT vikunja_id, labels_copied FROM vikunja_imports ORDER BY vikunja_id`)
	if err != nil {
		t.Fatal(err)
	}
	copied, err := pgx.CollectRows(marks, pgx.RowToStructByPos[importMark])
	if err != nil {
		t.Fatal(err)
	}
	wantCopied := []importMark{{301, false}, {302, true}, {303, true}, {304, true}}
	if !reflect.DeepEqual(copied, wantCopied) {
		t.Fatalf("labels_copied %+v, want %+v", copied, wantCopied)
	}
}

// importMark is an import record's labels_copied mark.
type importMark struct {
	Task   int64
	Copied bool
}

// TestGrantWorkerReadsImportSnapshots: the worker role reads an imported
// task's creator (GordonTaskByKey, from tasks.created_by, not the
// snapshot's other creator), and of the
// import snapshots the previous release reads, of
// vikunja_imports may read only vikunja_id and snapshot: its other
// columns, and every write, are refused.
func TestGrantWorkerReadsImportSnapshots(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	gid := importTaskAs(t, owner, dbURL, 2309, "eric")
	storetest.Exec(t, dbURL, `INSERT INTO vikunja_imports (vikunja_id, task_id, vikunja_project_id, snapshot)
		SELECT task_key, id, $2, $3::jsonb FROM tasks WHERE task_key = $1`, int64(2309), int64(importProject),
		`{"id":2309,"created_by":{"username":"someone"}}`)
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if g, ok, err := ws.GordonTaskByKey(ctx, 2309); !ok || err != nil || g.ID != gid || g.Creator != "eric" {
		t.Fatalf("worker GordonTaskByKey = %d (creator %q), %v, %v; want %d by eric", g.ID, g.Creator, ok, err, gid)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var vikunjaID int64
	var creator string
	if err := conn.QueryRow(ctx, `SELECT vikunja_id, snapshot->'created_by'->>'username' FROM vikunja_imports`).
		Scan(&vikunjaID, &creator); err != nil || vikunjaID != 2309 || creator != "someone" {
		t.Fatalf("worker read of the snapshot = %d, %q, %v; want 2309, someone", vikunjaID, creator, err)
	}
	for _, q := range []string{
		`SELECT task_id FROM vikunja_imports`,
		`SELECT vikunja_project_id FROM vikunja_imports`,
		`SELECT imported_at FROM vikunja_imports`,
		`INSERT INTO vikunja_imports (vikunja_id, task_id, vikunja_project_id, snapshot) VALUES (1, 1, 1, '{}')`,
		`UPDATE vikunja_imports SET snapshot = '{}'`,
		`DELETE FROM vikunja_imports`,
	} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("worker %s = %v, want permission denied", q, err)
		}
	}
}
