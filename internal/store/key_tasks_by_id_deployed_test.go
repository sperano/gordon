package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// migratedAsDeployed is a database every v2 migration before
// dropTasksTaskKey but keyTasksByID and taskTriggersByID reached, the
// vikunja_id drop included, as a deployed one was when the release
// re-keying the tasks reached it; seed writes its rows, then the two
// migrations apply in name order.
func migratedAsDeployed(t *testing.T, seed func(dbURL string)) string {
	t.Helper()
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.MigrateV2Before(ctx, keyTasksByID); err != nil {
		t.Fatal(err)
	}
	for _, name := range store.MigrationNamesV2() {
		if name > keyTasksByID && name != taskTriggersByID && name < dropTasksTaskKey {
			if err := s.ApplyV2(ctx, name); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
	}
	var vikunjaColumns int64
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND column_name = 'vikunja_id'`, nil, &vikunjaColumns)
	if vikunjaColumns != 0 {
		t.Fatalf("%d vikunja_id columns left after %s; want none", vikunjaColumns, dropTaskKeyVikunjaID)
	}
	seed(dbURL)
	for _, name := range []string{keyTasksByID, taskTriggersByID} {
		if err := s.ApplyV2(ctx, name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	return dbURL
}

// TestKeyTasksByIDAfterTheVikunjaIDDrop: on a database where the
// vikunja_id columns are gone, the re-key moves the task_key columns to
// each task's Gordon id (B's key to its id while A's moves into B's
// former key, a key naming no task out of every task's way), and the
// triggers then write the Gordon id there.
func TestKeyTasksByIDAfterTheVikunjaIDDrop(t *testing.T) {
	dbURL := migratedAsDeployed(t, func(dbURL string) {
		storetest.Exec(t, dbURL, `INSERT INTO tasks (id, task_key, project, title, status, mode)
			OVERRIDING SYSTEM VALUE VALUES ($1, $2, 'gordon', 'A', 'running', 'do'), ($3, $4, 'gordon', 'B', 'backlog', 'do')`,
			rekeyA, rekeyAKey, rekeyB, rekeyBKey)
		storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (task_key, source, kind, key, ref) VALUES
			($1, 'gordon', 'owner_message', 'a', ''), ($2, 'gordon', 'owner_message', 'b', ''),
			($3, 'gordon', 'owner_message', 'orphan', '')`, rekeyAKey, rekeyBKey, rekeyOrphan)
		storetest.Exec(t, dbURL, `INSERT INTO ntfy_sends (task_key, head_sha, attempt) VALUES ($1, $3, 1), ($2, $3, 1)`,
			rekeyAKey, rekeyBKey, rekeySHA)
	})
	expectInt64s(t, dbURL, "thread a, b, orphan",
		`SELECT task_key FROM transcript_entries WHERE key IN ('a', 'b', 'orphan') ORDER BY key`,
		[]int64{rekeyA, rekeyB, rekeyOrphan + rekeyOffset})
	expectInt64s(t, dbURL, "ntfy sends", `SELECT task_key FROM ntfy_sends ORDER BY task_key`, []int64{rekeyA, rekeyB})
	expectInt64s(t, dbURL, "task keys", `SELECT task_key FROM tasks WHERE title IN ('A', 'B') ORDER BY id`, []int64{rekeyA, rekeyB})

	storetest.Exec(t, dbURL, `UPDATE tasks SET description = 'd', description_edited_at = now(), description_edited_by = 'eric'
		WHERE id = $1`, rekeyA)
	expectInt64s(t, dbURL, "edit entry", `SELECT task_key FROM transcript_entries WHERE detail = 'edit-description'`,
		[]int64{rekeyA})
}
