package store_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// stopReadingVikunja is the migration making the task key a plain
// column, copying imported tasks' creators and dropping what no release
// reads of Vikunja's.
const stopReadingVikunja = "202612170304_stop_reading_vikunja.sql"

// backfillTaskCreators is the migration copying imported tasks' creators,
// kept apart from stopReadingVikunja's exclusive lock on tasks.
const backfillTaskCreators = "202612170338_backfill_task_creators.sql"

// untilRekey is the migration re-keying every task by its Gordon id: the
// tests of the migrations before it read the task keys they left.
const untilRekey = "202612170633_key_tasks_by_id.sql"

// migratedFromBefore opens a database migrated up to before, lets seed
// write into it, then applies every migration and connects to it.

func migratedFromBefore(t *testing.T, before string, seed func(dbURL string)) (*store.Store, *pgx.Conn, string) {
	t.Helper()
	return migratedBetween(t, before, "", seed)
}

// migratedBetween is migratedFromBefore stopping before the migration
// named until instead ("" for none).
func migratedBetween(t *testing.T, before, until string, seed func(dbURL string)) (*store.Store, *pgx.Conn, string) {
	t.Helper()
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.MigrateV2Before(ctx, before); err != nil {
		t.Fatal(err)
	}
	seed(dbURL)
	if until == "" {
		if _, err := s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	} else {
		applyV2Between(t, s, before, until)
	}
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(ctx) })
	return s, conn, dbURL
}

// TestStopReadingVikunjaKeepsKeysAndCreators: an imported task keeps its
// Vikunja id as its task key and gets its snapshot's creator (none when
// the snapshot names none); a task Gordon created keeps its Gordon id as
// its key, without a creator.
func TestStopReadingVikunjaKeepsKeysAndCreators(t *testing.T) {
	var gordonOnly int64
	_, conn, _ := migratedBetween(t, stopReadingVikunja, untilRekey, func(dbURL string) {
		seedImportedTask(t, dbURL, 301, `{"id":301,"created_by":{"username":"eric"}}`)
		seedImportedTask(t, dbURL, 302, `{"id":302}`)
		storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, status, mode, create_key)
			VALUES ('gordon', 'G', 'backlog', 'do', 'k') RETURNING id`, nil, &gordonOnly)
	})
	cases := []struct {
		id      string
		key     int64
		creator *string
	}{
		{"task_key = 301", 301, ptr("eric")},
		{"task_key = 302", 302, nil},
		{"create_key = 'k'", gordonOnly, nil},
	}
	for _, c := range cases {
		var key int64
		var creator *string
		if err := conn.QueryRow(ctx, `SELECT task_key, created_by FROM tasks WHERE `+c.id).
			Scan(&key, &creator); err != nil {
			t.Fatalf("%s: %v", c.id, err)
		}
		if key != c.key || !equalPtr(creator, c.creator) {
			t.Errorf("%s: key %d, creator %v; want %d, %v", c.id, key, deref(creator), c.key, deref(c.creator))
		}
	}
}

// TestCreatorsBackfillIsItsOwnMigration: the migration holding the
// exclusive lock on tasks adds created_by without filling it; the
// backfill migration fills it.
func TestCreatorsBackfillIsItsOwnMigration(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.MigrateV2Before(ctx, stopReadingVikunja); err != nil {
		t.Fatal(err)
	}
	seedImportedTask(t, dbURL, 301, `{"id":301,"created_by":{"username":"eric"}}`)
	if err := s.ApplyV2(ctx, stopReadingVikunja); err != nil {
		t.Fatal(err)
	}
	creator := func() string {
		var c *string
		storetest.QueryRow(t, dbURL, `SELECT created_by FROM tasks WHERE vikunja_id = 301`, nil, &c)
		return deref(c)
	}
	if got := creator(); got != "<nil>" {
		t.Errorf("creator before the backfill %q, want <nil>", got)
	}
	if err := s.ApplyV2(ctx, backfillTaskCreators); err != nil {
		t.Fatal(err)
	}
	if got := creator(); got != "eric" {
		t.Errorf("creator after the backfill %q, want eric", got)
	}
}

// TestCreatorsBackfillTimesOutOnAHeldRow: the backfill gives up on a
// task row another transaction holds, with Postgres' lock-not-available
// error, instead of waiting on it.
func TestCreatorsBackfillTimesOutOnAHeldRow(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.MigrateV2Before(ctx, backfillTaskCreators); err != nil {
		t.Fatal(err)
	}
	seedImportedTask(t, dbURL, 302, `{"id":302,"created_by":{"username":"eric"}}`)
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
	if _, err := tx.Exec(ctx, `SELECT 1 FROM tasks WHERE vikunja_id = 302 FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	// The guard only ends a wait the migration's lock_timeout failed to.
	guarded, cancel := context.WithTimeout(ctx, lockWaitGuard)
	defer cancel()
	err = s.ApplyV2(guarded, backfillTaskCreators)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != lockNotAvailable {
		t.Fatalf("backfill behind a held task row = %v, want Postgres error %s", err, lockNotAvailable)
	}
}

// TestTaskKeyDefaults: once migrated (up to the drop of the Vikunja id),
// the task key is a plain NOT NULL column a new row may set; one that
// does not takes its Vikunja id (a previous release's seed row) or else
// its Gordon id.
func TestTaskKeyDefaults(t *testing.T) {
	_, conn, _ := migratedBetween(t, stopReadingVikunja, dropVikunjaData, func(string) {})
	var generated string
	var notNull bool
	if err := conn.QueryRow(ctx, `SELECT attgenerated::text, attnotnull FROM pg_attribute
		WHERE attrelid = 'tasks'::regclass AND attname = 'task_key'`).Scan(&generated, &notNull); err != nil {
		t.Fatal(err)
	}
	if generated != "" || !notNull {
		t.Errorf("task_key attgenerated %q, not null %v; want a plain NOT NULL column", generated, notNull)
	}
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
	if _, key := insert(", vikunja_id", ", 555"); key != 555 {
		t.Errorf("seeded task's key %d, want its Vikunja id 555", key)
	}
	if _, key := insert(", task_key", ", 777"); key != 777 {
		t.Errorf("keyed task's key %d, want 777", key)
	}
}

// TestStopReadingVikunjaDrops: the project snapshots, the Vikunja run
// names mark and the imported comments' update times are gone, and an
// attachment's Vikunja path defaults to empty (until its drop).
func TestStopReadingVikunjaDrops(t *testing.T) {
	_, conn, _ := migratedBetween(t, stopReadingVikunja, dropVikunjaData, func(string) {})
	var table *string
	if err := conn.QueryRow(ctx, `SELECT to_regclass('vikunja_project_imports')::text`).Scan(&table); err != nil {
		t.Fatal(err)
	}
	if table != nil {
		t.Errorf("vikunja_project_imports is %q, want dropped", *table)
	}
	for _, c := range [][2]string{{"tasks", "vikunja_run_names"}, {"transcript_entries", "source_updated_at"}} {
		var n int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE table_name = $1 AND column_name = $2`, c[0], c[1]).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s.%s still exists", c[0], c[1])
		}
	}
	var def string
	if err := conn.QueryRow(ctx, `SELECT column_default FROM information_schema.columns
		WHERE table_name = 'task_attachments' AND column_name = 'source_path'`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	if def != "''::text" {
		t.Errorf("source_path default %q, want ''::text", def)
	}
}

// TestSubtaskEventsIgnoreTheImportSetting: with gordon.import on, which
// only the retired import set, a new subtask and its close still go on
// the parent's transcript.
func TestSubtaskEventsIgnoreTheImportSetting(t *testing.T) {
	_, conn, dbURL := migratedFromBefore(t, stopReadingVikunja, func(string) {})
	var parent, child int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, status, mode)
		VALUES ('gordon', 'P', 'backlog', 'do') RETURNING id`, nil, &parent)
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, status, mode)
		VALUES ('gordon', 'C', 'backlog', 'do') RETURNING id`, nil, &child)
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('gordon.import', 'on', true)`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO task_relations (task_id, kind, other_id) VALUES ($1, 'parent', $2)`,
			child, parent); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE tasks SET status = 'done' WHERE id = $1`, child)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := conn.Query(ctx, `SELECT detail FROM transcript_entries
		WHERE task_key = $1 AND kind = 'subtask_event' ORDER BY id`, parent)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "added" || got[1] != "done" {
		t.Errorf("parent's subtask events %q, want [added done]", got)
	}
}

// applyV2Between applies the v2 migrations from the one named from up
// to before the one named until, one at a time.
func applyV2Between(t *testing.T, s *store.Store, from, until string) {
	t.Helper()
	names := store.MigrationNamesV2()
	start, end := slices.Index(names, from), slices.Index(names, until)
	if start < 0 || end < start {
		t.Fatalf("v2 migrations %s..%s not in order in %v", from, until, names)
	}
	for _, name := range names[start:end] {
		if err := s.ApplyV2(ctx, name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

// v2MigrationsAfter returns the v2 migrations keyed after name.
func v2MigrationsAfter(t *testing.T, name string) []string {
	t.Helper()
	names := store.MigrationNamesV2()
	i := slices.Index(names, name)
	if i < 0 {
		t.Fatalf("v2 migration %s not in %v", name, names)
	}
	return names[i+1:]
}

func ptr(s string) *string { return &s }

func equalPtr(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
