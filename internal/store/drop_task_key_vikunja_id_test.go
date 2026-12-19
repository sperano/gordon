package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// dropTaskKeyVikunjaID is the migration dropping the vikunja_id columns
// taskKeyColumns kept beside task_key, with their sync trigger.
const dropTaskKeyVikunjaID = "202612192226_drop_task_key_vikunja_id.sql"

// taskKeyIndexesRenamed are the task_key indexes once
// dropTaskKeyVikunjaID gave them the names of the vikunja_id indexes
// they replaced, as pg_indexes reports them.
var taskKeyIndexesRenamed = map[string]string{
	"agent_sessions_task": "CREATE INDEX agent_sessions_task ON public.agent_sessions USING btree (task_key, updated_at)",
	"ntfy_sends_pkey":     "CREATE UNIQUE INDEX ntfy_sends_pkey ON public.ntfy_sends USING btree (task_key, head_sha, attempt)",
	"post_merge_steps_declared": "CREATE UNIQUE INDEX post_merge_steps_declared ON public.post_merge_steps " +
		"USING btree (task_key, \"position\") WHERE (merge_sha IS NULL)",
	"post_merge_steps_bound": "CREATE UNIQUE INDEX post_merge_steps_bound ON public.post_merge_steps " +
		"USING btree (task_key, merge_sha, \"position\") WHERE (merge_sha IS NOT NULL)",
	"pull_request_files_task": "CREATE INDEX pull_request_files_task ON public.pull_request_files USING btree (task_key)",
	"run_streams_task":        "CREATE INDEX run_streams_task ON public.run_streams USING btree (task_key, created_at)",
	"run_streams_build":       "CREATE INDEX run_streams_build ON public.run_streams USING btree (run_name) WHERE (task_key = 0)",
	"transcript_entries_task": "CREATE INDEX transcript_entries_task ON public.transcript_entries USING btree (task_key, id)",
}

// taskKeys reads table's task_key values, in order.
func taskKeys(t *testing.T, dbURL, table string) string {
	t.Helper()
	var got string
	storetest.QueryRow(t, dbURL, `SELECT coalesce(string_agg(task_key::text, ',' ORDER BY task_key), '') FROM `+table,
		nil, &got)
	return got
}

// TestDropTaskKeyVikunjaIDColumns: once migrated, no renamed table has
// a vikunja_id column or a check on it, and the sync trigger and its
// function are gone.
func TestDropTaskKeyVikunjaIDColumns(t *testing.T) {
	_, dbURL := storetest.Open(t)
	for _, kt := range keyedTables {
		var columns, checks, triggers int
		storetest.QueryRow(t, dbURL, `SELECT
				(SELECT count(*) FROM pg_attribute WHERE attrelid = $1::text::regclass
					AND attname = 'vikunja_id' AND NOT attisdropped),
				(SELECT count(*) FROM pg_constraint WHERE conname = $1::text || '_vikunja_id_check'),
				(SELECT count(*) FROM pg_trigger WHERE tgrelid = $1::text::regclass AND tgname = '_task_key_sync')`,
			[]any{kt.name}, &columns, &checks, &triggers)
		if columns != 0 || checks != 0 || triggers != 0 {
			t.Errorf("%s: vikunja_id columns %d, checks %d, sync triggers %d; want none", kt.name, columns, checks, triggers)
		}
	}
	var functions int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM pg_proc WHERE proname = 'task_key_sync'`, nil, &functions)
	if functions != 0 {
		t.Errorf("task_key_sync functions = %d, want 0", functions)
	}
}

// TestDropTaskKeyVikunjaIDIndexes: once migrated, the task_key indexes
// carry the names of the vikunja_id ones they replaced, ntfy_sends'
// being its primary key, and no twin keeps its _task_key name.
func TestDropTaskKeyVikunjaIDIndexes(t *testing.T) {
	_, dbURL := storetest.Open(t)
	for name, want := range taskKeyIndexesRenamed {
		var def string
		storetest.QueryRow(t, dbURL, `SELECT coalesce((SELECT indexdef FROM pg_indexes WHERE indexname = $1), '')`,
			[]any{name}, &def)
		if def != want {
			t.Errorf("%s = %q, want %q", name, def, want)
		}
	}
	for name := range taskKeyIndexes {
		var left int
		storetest.QueryRow(t, dbURL, `SELECT count(*) FROM pg_indexes WHERE indexname = $1`, []any{name}, &left)
		if left != 0 {
			t.Errorf("index %s still exists", name)
		}
	}
	var kind string
	storetest.QueryRow(t, dbURL, `SELECT contype::text FROM pg_constraint WHERE conname = 'ntfy_sends_pkey'`, nil, &kind)
	if kind != "p" {
		t.Errorf("ntfy_sends_pkey constraint type = %q, want p (primary key)", kind)
	}
}

// TestDropTaskKeyVikunjaIDKeepsRows: every row the previous release
// wrote by vikunja_id keeps its task_key, a build stream's 0 included.
func TestDropTaskKeyVikunjaIDKeepsRows(t *testing.T) {
	_, _, dbURL := migratedFromBefore(t, dropTaskKeyVikunjaID, func(dbURL string) {
		for i, kt := range keyedTables {
			storetest.Exec(t, dbURL, fmt.Sprintf(kt.insert, "vikunja_id"), int64(i+1))
		}
		storetest.Exec(t, dbURL, `INSERT INTO run_streams (task_uid, run_name, vikunja_id) VALUES ('c3', 'build-1', 0)`)
	})
	for i, kt := range keyedTables {
		want := fmt.Sprint(i + 1)
		if kt.name == "run_streams" {
			want = "0," + want
		}
		if got := taskKeys(t, dbURL, kt.name); got != want {
			t.Errorf("%s task keys = %q, want %q", kt.name, got, want)
		}
	}
}

// TestDropTaskKeyVikunjaIDNtfySendsUnique: the primary key refuses a
// second send of one task's head and attempt.
func TestDropTaskKeyVikunjaIDNtfySendsUnique(t *testing.T) {
	_, dbURL := storetest.Open(t)
	conn := connect(t, dbURL)
	const insert = `INSERT INTO ntfy_sends (task_key, head_sha, attempt) VALUES (4, 'abc', 1)`
	if _, err := conn.Exec(ctx, insert); err != nil {
		t.Fatal(err)
	}
	_, err := conn.Exec(ctx, insert)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "ntfy_sends_pkey" {
		t.Fatalf("second send = %v, want a violation of ntfy_sends_pkey", err)
	}
}

// TestDropTaskKeyVikunjaIDTitleOnlyAsk: once migrated, the title-only
// creation ask's marker reads the spec of the entry's own task_key: it
// marks the ask of a task created without a description, and leaves the
// asks of tasks created with one, started, or asked another text alone.
func TestDropTaskKeyVikunjaIDTitleOnlyAsk(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := createAskTask(t, s, dbURL, "after-drop", "Title only", "", "ask")
	described := createAskTask(t, s, dbURL, "described", "Described", "Do it", "ask")
	started := createAskTask(t, s, dbURL, "started", "Started", "", "start")
	mismatched := createAskTask(t, s, dbURL, "mismatched", "Expected", "", "ask")
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (task_key, source, kind, author, detail, body, key)
		VALUES ($1, 'gordon', 'owner_message', 'eric', 'ask', 'Title only', $2),
		       ($3, 'gordon', 'owner_message', 'eric', 'ask', 'Described', $4),
		       ($5, 'gordon', 'owner_message', 'eric', 'ask', 'Started', $6),
		       ($7, 'gordon', 'owner_message', 'eric', 'ask', 'Different', $8)`,
		id, creationAskKey(id), described, creationAskKey(described),
		started, creationAskKey(started), mismatched, creationAskKey(mismatched))
	assertAskRef(t, s, id, "creation/title-only")
	assertAskRef(t, s, described, "")
	assertAskRef(t, s, started, "")
	assertAskRef(t, s, mismatched, "")
}

// TestDropTaskKeyVikunjaIDWorkerGrant: the worker's grants apply once
// the column is gone, and they let it move a pull request's files to
// another task by task_key.
func TestDropTaskKeyVikunjaIDWorkerGrant(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	const upsert = `INSERT INTO pull_request_files (repository, number, task_key, head_sha, files, state)
		VALUES ('sperano/gordon', 7, $1, 'abc', '{a.go}', 'open')
		ON CONFLICT (repository, number) DO UPDATE SET task_key = EXCLUDED.task_key, head_sha = EXCLUDED.head_sha`
	for _, key := range []int64{5, 7} {
		if _, err := conn.Exec(ctx, upsert, key); err != nil {
			t.Fatalf("worker upsert of task %d = %v", key, err)
		}
		if got, want := taskKeys(t, dbURL, "pull_request_files"), fmt.Sprint(key); got != want {
			t.Errorf("after the upsert of task %d: task keys = %q, want %q", key, got, want)
		}
	}
}

// TestDropTaskKeyVikunjaIDTimesOutBehindAReader: the migration gives up,
// with Postgres' lock-not-available error, behind a transaction reading
// a task's transcript instead of stalling every pod's traffic behind it.
func TestDropTaskKeyVikunjaIDTimesOutBehindAReader(t *testing.T) {
	s, dbURL := beforeVikunjaIDDrop(t)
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
	err = s.ApplyV2(guarded, dropTaskKeyVikunjaID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != lockNotAvailable {
		t.Fatalf("migration behind a reader of transcript_entries = %v, want Postgres error %s", err, lockNotAvailable)
	}
}
