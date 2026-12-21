package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// dropVikunjaData is the migration dropping tasks' Vikunja ids, the
// import snapshots and attachments' Vikunja ids and paths.
const dropVikunjaData = "202612170408_drop_vikunja_data.sql"

// importedAttachment is the Vikunja id of the attachment
// TestDropVikunjaDataKeepsRows imports.
const importedAttachment = 77

// TestDropVikunjaDataKeepsRows: an imported task keeps its Vikunja id as
// its key and its creator, a Gordon task its own key, and an imported
// attachment (no upload) stays readable with its content.
func TestDropVikunjaDataKeepsRows(t *testing.T) {
	var gordonOnly, attachment int64
	s, conn, _ := migratedBetween(t, dropVikunjaData, untilRekey, func(dbURL string) {
		seedImportedTask(t, dbURL, 301, `{"id":301,"created_by":{"username":"eric"}}`)
		storetest.Exec(t, dbURL, `UPDATE tasks SET created_by = 'eric' WHERE vikunja_id = 301`)
		storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, status, mode, create_key)
			VALUES ('gordon', 'G', 'backlog', 'do', 'k') RETURNING id`, nil, &gordonOnly)
		storetest.QueryRow(t, dbURL, `INSERT INTO task_attachments
				(vikunja_id, task_id, file_name, content_type, size, created_at, author, source_path, bytes, sha256)
			SELECT $1, id, 'old.png', 'image/png', 3, now(), 'eric', '/tasks/301/attachments/77', 3, sha256('png')
			FROM tasks WHERE vikunja_id = 301 RETURNING id`, []any{importedAttachment}, &attachment)
		storetest.Exec(t, dbURL, `INSERT INTO task_attachment_chunks (attachment_id, n, data) VALUES ($1, 0, 'png')`,
			attachment)
	})
	var key int64
	var creator *string
	if err := conn.QueryRow(ctx, `SELECT task_key, created_by FROM tasks WHERE title = 'T'`).
		Scan(&key, &creator); err != nil {
		t.Fatal(err)
	}
	if key != 301 || deref(creator) != "eric" {
		t.Errorf("imported task: key %d, creator %s; want 301, eric", key, deref(creator))
	}
	if err := conn.QueryRow(ctx, `SELECT task_key FROM tasks WHERE create_key = 'k'`).Scan(&key); err != nil {
		t.Fatal(err)
	}
	if key != gordonOnly {
		t.Errorf("Gordon task's key %d, want its id %d", key, gordonOnly)
	}
	meta, got := content(t, s, attachment)
	if string(got) != "png" || meta.FileName != "old.png" {
		t.Errorf("imported attachment %q, content %q; want old.png, png", meta.FileName, got)
	}
}

// TestDropVikunjaDataDrops: the Vikunja id columns, the attachments'
// path, the import snapshots and the checks naming them are gone.
func TestDropVikunjaDataDrops(t *testing.T) {
	_, conn, _ := migratedFromBefore(t, dropVikunjaData, func(string) {})
	var table *string
	if err := conn.QueryRow(ctx, `SELECT to_regclass('vikunja_imports')::text`).Scan(&table); err != nil {
		t.Fatal(err)
	}
	if table != nil {
		t.Errorf("vikunja_imports is %q, want dropped", *table)
	}
	for _, c := range [][2]string{{"tasks", "vikunja_id"}, {"task_attachments", "vikunja_id"},
		{"task_attachments", "source_path"}} {
		var n int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE table_name = $1 AND column_name = $2`, c[0], c[1]).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s.%s still exists", c[0], c[1])
		}
	}
	for _, name := range []string{"tasks_gordon_only_id_floor", "task_attachments_source_path"} {
		var n int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE conname = $1`, name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("constraint %s still exists", name)
		}
	}
}

// TestDropVikunjaDataTaskKeys: a new task without a key takes its Gordon
// id, one with a key keeps it.
func TestDropVikunjaDataTaskKeys(t *testing.T) {
	_, conn, _ := migratedBetween(t, dropVikunjaData, dropTasksTaskKey, func(string) {})
	insert := func(cols, vals string) (id, key int64) {
		t.Helper()
		if err := conn.QueryRow(ctx, `INSERT INTO tasks (project, title, status, mode`+cols+`)
			VALUES ('gordon', 'T', 'backlog', 'do'`+vals+`) RETURNING id, task_key`).Scan(&id, &key); err != nil {
			t.Fatal(err)
		}
		return id, key
	}
	if id, key := insert("", ""); key != id {
		t.Errorf("new task's key %d, want its Gordon id %d", key, id)
	}
	if _, key := insert(", task_key", ", 777"); key != 777 {
		t.Errorf("keyed task's key %d, want 777", key)
	}
}

// TestDropVikunjaDataRefusesAttachmentWithoutUpload: once the Vikunja id
// is gone, a new attachment must name its upload.
func TestDropVikunjaDataRefusesAttachmentWithoutUpload(t *testing.T) {
	_, conn, dbURL := migratedFromBefore(t, dropVikunjaData, func(string) {})
	var task int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, status, mode)
		VALUES ('gordon', 'T', 'backlog', 'do') RETURNING id`, nil, &task)
	_, err := conn.Exec(ctx, `INSERT INTO task_attachments (task_id, file_name, size, created_at, bytes, sha256)
		VALUES ($1, 'a.png', 1, now(), 1, sha256('a'))`, task)
	if pgErr := (*pgconn.PgError)(nil); !errors.As(err, &pgErr) || pgErr.ConstraintName != "task_attachments_origin" {
		t.Fatalf("an attachment without an upload: %v, want task_attachments_origin's violation", err)
	}
}

// TestDropVikunjaDataTimesOutBehindAReader: the drop gives up, with
// Postgres' lock-not-available error, behind a transaction reading
// tasks instead of stalling every pod's task traffic behind it.
func TestDropVikunjaDataTimesOutBehindAReader(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.MigrateV2Before(ctx, dropVikunjaData); err != nil {
		t.Fatal(err)
	}
	holder, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { holder.Close(ctx) }) //nolint:errcheck // test teardown
	tx, err := holder.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tx.Rollback(ctx) }) //nolint:errcheck // never committed
	if _, err := tx.Exec(ctx, `SELECT count(*) FROM tasks`); err != nil {
		t.Fatal(err)
	}
	// The guard only ends a wait the migration's lock_timeout failed to.
	guarded, cancel := context.WithTimeout(ctx, lockWaitGuard)
	defer cancel()
	err = s.ApplyV2(guarded, dropVikunjaData)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != lockNotAvailable {
		t.Fatalf("drop behind a reader of tasks = %v, want Postgres error %s", err, lockNotAvailable)
	}
}
