package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// taskKeyColumns is the migration renaming the vikunja_id columns of
// the tables naming a task by its key to task_key: the first of four,
// adding the column and its sync trigger.
const taskKeyColumns = "202612170732_task_key_columns.sql"

// taskKeyBackfill is the second, filling the rows written before the
// first and validating its checks.
const taskKeyBackfill = "202612170747_task_key_backfill.sql"

// taskKeyNotNull is the fourth, setting task_key NOT NULL.
const taskKeyNotNull = "202612170749_task_key_not_null.sql"

// provedNotNull is PostgreSQL's DEBUG1 message for a SET NOT NULL a
// validated check proves without scanning the table, for table.column.
const provedNotNull = `existing constraints on column "%s.task_key" are sufficient to prove that it does not contain nulls`

// notNullViolation is PostgreSQL's SQLSTATE for a NOT NULL failure.
const notNullViolation = "23502"

// keyedTable is a table taskKeyColumns renames the key column of, with
// an INSERT of one row whose key column is %s and key $1.
type keyedTable struct {
	name, insert string
}

// keyedTables are every table taskKeyColumns renames the key column of.
var keyedTables = []keyedTable{
	{"agent_sessions", `INSERT INTO agent_sessions (task_uid, %s, run_name, session_id, body, bytes, sha256)
		VALUES ('a1', $1, 'grdn-r1', gen_random_uuid(), '\x00', 1, decode(repeat('00', 32), 'hex'))`},
	{"ntfy_sends", `INSERT INTO ntfy_sends (%s, head_sha, attempt) VALUES ($1, 'abc', 1)`},
	{"post_merge_steps", `INSERT INTO post_merge_steps (%s, position, recipe) VALUES ($1, 1, 'dns')`},
	{"pull_request_files", `INSERT INTO pull_request_files (repository, number, %s) VALUES ('sperano/gordon', 7, $1)`},
	{"run_deliveries", `INSERT INTO run_deliveries (run_name, inbox_id, %s, queued_run, queued_inbox, source, body)
		VALUES ('grdn-r1', 1, $1, 'grdn-r1', 1, 'gordon', 'hi')`},
	{"run_streams", `INSERT INTO run_streams (task_uid, run_name, %s) VALUES ('b2', 'grdn-r1', $1)`},
	{"task_pull_requests", `INSERT INTO task_pull_requests (repository, number, %s) VALUES ('sperano/gordon', 7, $1)`},
	{"transcript_entries", `INSERT INTO transcript_entries (%s, source, kind) VALUES ($1, 'gordon', 'notice')`},
}

// beforeVikunjaIDDrop opens a database migrated up to
// dropTaskKeyVikunjaID: vikunja_id is still kept beside task_key.
func beforeVikunjaIDDrop(t *testing.T) (*store.Store, string) {
	t.Helper()
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.MigrateV2Before(ctx, dropTaskKeyVikunjaID); err != nil {
		t.Fatal(err)
	}
	return s, dbURL
}

// applyV2After applies the v2 migrations keyed after name, leaving name
// itself unapplied: the current grants name the tables they create.
func applyV2After(t *testing.T, s *store.Store, name string) {
	t.Helper()
	names := store.MigrationNamesV2()
	i := slices.Index(names, name)
	if i < 0 {
		t.Fatalf("v2 migration %s not in %v", name, names)
	}
	for _, later := range names[i+1:] {
		if err := s.ApplyV2(ctx, later); err != nil {
			t.Fatalf("%s: %v", later, err)
		}
	}
}

// keys reads table's (task_key, vikunja_id) pairs, by task_key.
func keys(t *testing.T, dbURL, table string) string {
	t.Helper()
	var got string
	storetest.QueryRow(t, dbURL, `SELECT coalesce(string_agg(task_key || '/' || vikunja_id, ',' ORDER BY task_key), '')
		FROM `+table, nil, &got)
	return got
}

// TestTaskKeyColumnsBackfill: each row the previous release wrote gets
// its vikunja_id as its task_key, a build stream's 0 included.
func TestTaskKeyColumnsBackfill(t *testing.T) {
	_, _, dbURL := migratedBetween(t, taskKeyColumns, dropTaskKeyVikunjaID, func(dbURL string) {
		for i, kt := range keyedTables {
			storetest.Exec(t, dbURL, fmt.Sprintf(kt.insert, "vikunja_id"), int64(i+1))
		}
		storetest.Exec(t, dbURL, `INSERT INTO run_streams (task_uid, run_name, vikunja_id) VALUES ('c3', 'build-1', 0)`)
	})
	for i, kt := range keyedTables {
		want := fmt.Sprintf("%d/%d", i+1, i+1)
		if kt.name == "run_streams" {
			want = "0/0," + want
		}
		if got := keys(t, dbURL, kt.name); got != want {
			t.Errorf("%s keys = %q, want %q", kt.name, got, want)
		}
	}
}

// TestTaskKeyColumnsSyncInserts: a row the previous release inserts
// (vikunja_id) gets the same task_key, and one this release inserts
// (task_key) the same vikunja_id, in every renamed table.
func TestTaskKeyColumnsSyncInserts(t *testing.T) {
	for _, column := range []string{"vikunja_id", "task_key"} {
		t.Run(column, func(t *testing.T) {
			_, dbURL := beforeVikunjaIDDrop(t)
			for _, kt := range keyedTables {
				storetest.Exec(t, dbURL, fmt.Sprintf(kt.insert, column), int64(42))
				if got := keys(t, dbURL, kt.name); got != "42/42" {
					t.Errorf("%s keys after an insert of %s = %q, want 42/42", kt.name, column, got)
				}
			}
		})
	}
}

// TestTaskKeyColumnsRefuseNoKey: a row naming neither column is refused,
// as one without vikunja_id was.
func TestTaskKeyColumnsRefuseNoKey(t *testing.T) {
	_, dbURL := storetest.Open(t)
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `INSERT INTO transcript_entries (source, kind) VALUES ('gordon', 'notice')`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != notNullViolation {
		t.Fatalf("insert without a key = %v, want Postgres error %s", err, notNullViolation)
	}
}

// TestTaskKeyColumnsSyncUpdates: the worker role may move a pull
// request's files to another task by task_key, and vikunja_id follows
// until dropTaskKeyVikunjaID; an update of neither keeps both. (The
// previous release's upserts by vikunja_id are covered by
// TestTaskKeyColumnsSyncUpdatesEveryTable: the worker's grant names
// task_key alone since the drop.)
func TestTaskKeyColumnsSyncUpdates(t *testing.T) {
	owner, dbURL := beforeVikunjaIDDrop(t)
	// The grant names the tables the migrations keyed after the drop
	// create: apply them without it.
	applyV2After(t, owner, dropTaskKeyVikunjaID)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	const upsert = `INSERT INTO pull_request_files (repository, number, %[1]s, head_sha, files, state)
		VALUES ('sperano/gordon', 7, $1, 'abc', '{a.go}', 'open')
		ON CONFLICT (repository, number) DO UPDATE SET %[1]s = EXCLUDED.%[1]s, head_sha = EXCLUDED.head_sha`
	steps := []struct {
		stmt string
		key  int64
		want string
	}{
		{fmt.Sprintf(upsert, "task_key"), 5, "5/5"},
		{fmt.Sprintf(upsert, "task_key"), 7, "7/7"},
		{`UPDATE pull_request_files SET state = 'merged' WHERE number = $1`, 7, "7/7"},
	}
	for _, step := range steps {
		if _, err := conn.Exec(ctx, step.stmt, step.key); err != nil {
			t.Fatalf("worker %s = %v", step.stmt, err)
		}
		if got := keys(t, dbURL, "pull_request_files"); got != step.want {
			t.Errorf("after %s ($1 = %d): keys = %q, want %q", step.stmt, step.key, got, step.want)
		}
	}
}

// TestTaskKeyColumnsSyncUpdatesEveryTable: in every renamed table, an
// update of vikunja_id (the previous release) moves task_key with it,
// and one of task_key (this release) moves vikunja_id.
func TestTaskKeyColumnsSyncUpdatesEveryTable(t *testing.T) {
	_, dbURL := beforeVikunjaIDDrop(t)
	const byLegacy, byTaskKey = 9, 10
	for _, kt := range keyedTables {
		storetest.Exec(t, dbURL, fmt.Sprintf(kt.insert, "task_key"), int64(8))
		storetest.Exec(t, dbURL, `UPDATE `+kt.name+` SET vikunja_id = $1`, int64(byLegacy))
		if got, want := keys(t, dbURL, kt.name), "9/9"; got != want {
			t.Errorf("%s keys after an update of vikunja_id = %q, want %q", kt.name, got, want)
		}
		storetest.Exec(t, dbURL, `UPDATE `+kt.name+` SET task_key = $1`, int64(byTaskKey))
		if got, want := keys(t, dbURL, kt.name), "10/10"; got != want {
			t.Errorf("%s keys after an update of task_key = %q, want %q", kt.name, got, want)
		}
	}
}

// TestTaskKeyColumnsConstraints: once migrated, task_key is NOT NULL in
// every renamed table, its range check is validated, and the NOT VALID
// stand-in for NOT NULL the backfill validated is gone.
func TestTaskKeyColumnsConstraints(t *testing.T) {
	_, dbURL := storetest.Open(t)
	for _, kt := range keyedTables {
		var notNull, validated bool
		var standIns int
		storetest.QueryRow(t, dbURL, `SELECT a.attnotnull,
				(SELECT convalidated FROM pg_constraint WHERE conname = $1::text || '_task_key_check'),
				(SELECT count(*) FROM pg_constraint WHERE conname = $1::text || '_task_key_not_null')
			FROM pg_attribute a WHERE a.attrelid = $1::text::regclass AND a.attname = 'task_key'`,
			[]any{kt.name}, &notNull, &validated, &standIns)
		if !notNull || !validated || standIns != 0 {
			t.Errorf("%s: task_key NOT NULL = %v, %s_task_key_check validated = %v, stand-ins left = %d; want true, true, 0",
				kt.name, notNull, kt.name, validated, standIns)
		}
	}
}

// TestTaskKeyBackfillBesideWriters: the backfill and the validation of
// the checks commit while another transaction holds uncommitted inserts
// (the previous release's, by vikunja_id) in every renamed table: they
// take no lock that waits on a pod's reads or writes.
func TestTaskKeyBackfillBesideWriters(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.MigrateV2Before(ctx, taskKeyBackfill); err != nil {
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
	for _, kt := range keyedTables {
		if _, err := tx.Exec(ctx, fmt.Sprintf(kt.insert, "vikunja_id"), int64(3)); err != nil {
			t.Fatalf("%s insert: %v", kt.name, err)
		}
	}
	// The guard only ends a wait the migration's lock_timeout failed to.
	guarded, cancel := context.WithTimeout(ctx, lockWaitGuard)
	defer cancel()
	if err := s.ApplyV2(guarded, taskKeyBackfill); err != nil {
		t.Fatalf("backfill beside uncommitted inserts = %v, want nil", err)
	}
}

// TestTaskKeyColumnsSyncBeforeOtherTriggers: the title-only creation
// ask's marker, a BEFORE trigger reading vikunja_id, marks an ask
// inserted with either column alone: the sync fires first.
func TestTaskKeyColumnsSyncBeforeOtherTriggers(t *testing.T) {
	for _, column := range []string{"vikunja_id", "task_key"} {
		t.Run(column, func(t *testing.T) {
			s, dbURL := beforeVikunjaIDDrop(t)
			id := createAskTask(t, s, dbURL, "by-"+column, "Title only", "", "ask")
			storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (`+column+`, source, kind, author, detail, body, key)
				VALUES ($1, 'gordon', 'owner_message', 'eric', 'ask', 'Title only', $2)`, id, creationAskKey(id))
			assertAskRef(t, s, id, "creation/title-only")
		})
	}
}

// TestTaskKeyColumnsTimesOutBehindAReader: the migration gives up, with
// Postgres' lock-not-available error, behind a transaction reading a
// task's transcript instead of stalling every pod's traffic behind it.
func TestTaskKeyColumnsTimesOutBehindAReader(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.MigrateV2Before(ctx, taskKeyColumns); err != nil {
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
	if _, err := tx.Exec(ctx, `SELECT count(*) FROM transcript_entries`); err != nil {
		t.Fatal(err)
	}
	// The guard only ends a wait the migration's lock_timeout failed to.
	guarded, cancel := context.WithTimeout(ctx, lockWaitGuard)
	defer cancel()
	err = s.ApplyV2(guarded, taskKeyColumns)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != lockNotAvailable {
		t.Fatalf("migration behind a reader of transcript_entries = %v, want Postgres error %s", err, lockNotAvailable)
	}
}

// TestTaskKeyNotNullScansNoTable: each SET NOT NULL of taskKeyNotNull
// is proved by the validated <table>_task_key_not_null check, not by a
// scan under ACCESS EXCLUSIVE: the check is still there when it runs.
func TestTaskKeyNotNullScansNoTable(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.MigrateV2Before(ctx, taskKeyNotNull); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgx.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeParams["client_min_messages"] = "debug1"
	var notices []string
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { notices = append(notices, n.Message) }
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(ctx) }) //nolint:errcheck // test teardown
	if err := store.ApplyV2On(ctx, conn, taskKeyNotNull); err != nil {
		t.Fatal(err)
	}
	for _, kt := range keyedTables {
		if want := fmt.Sprintf(provedNotNull, kt.name); !slices.Contains(notices, want) {
			t.Errorf("%s: no notice %q; SET NOT NULL scanned the table", kt.name, want)
		}
	}
}

// taskKeyIndexes are the index definitions 202612170748_task_key_indexes
// builds, as pg_indexes reports them.
var taskKeyIndexes = map[string]string{
	"agent_sessions_task_key": "CREATE INDEX agent_sessions_task_key ON public.agent_sessions USING btree (task_key, updated_at)",
	"ntfy_sends_task_key":     "CREATE UNIQUE INDEX ntfy_sends_task_key ON public.ntfy_sends USING btree (task_key, head_sha, attempt)",
	"post_merge_steps_declared_task_key": "CREATE UNIQUE INDEX post_merge_steps_declared_task_key ON public.post_merge_steps " +
		"USING btree (task_key, \"position\") WHERE (merge_sha IS NULL)",
	"post_merge_steps_bound_task_key": "CREATE UNIQUE INDEX post_merge_steps_bound_task_key ON public.post_merge_steps " +
		"USING btree (task_key, merge_sha, \"position\") WHERE (merge_sha IS NOT NULL)",
	"pull_request_files_task_key": "CREATE INDEX pull_request_files_task_key ON public.pull_request_files USING btree (task_key)",
	"run_streams_task_key":        "CREATE INDEX run_streams_task_key ON public.run_streams USING btree (task_key, created_at)",
	"run_streams_build_task_key":  "CREATE INDEX run_streams_build_task_key ON public.run_streams USING btree (run_name) WHERE (task_key = 0)",
	"transcript_entries_task_key": "CREATE INDEX transcript_entries_task_key ON public.transcript_entries USING btree (task_key, id)",
}

// TestTaskKeyIndexes: until dropTaskKeyVikunjaID renames them, every
// task_key twin of a vikunja_id index exists with its columns,
// uniqueness and predicate.
func TestTaskKeyIndexes(t *testing.T) {
	_, dbURL := beforeVikunjaIDDrop(t)
	for name, want := range taskKeyIndexes {
		var def string
		storetest.QueryRow(t, dbURL, `SELECT coalesce((SELECT indexdef FROM pg_indexes WHERE indexname = $1), '')`,
			[]any{name}, &def)
		if def != want {
			t.Errorf("%s = %q, want %q", name, def, want)
		}
	}
}
