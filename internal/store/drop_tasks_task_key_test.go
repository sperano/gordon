package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store/storetest"
)

// dropTasksTaskKey is the migration dropping tasks.task_key, its index
// and the trigger filling it.
const dropTasksTaskKey = "202612210109_drop_tasks_task_key.sql"

// TestDropTasksTaskKey: once migrated, tasks has no task_key column, no
// tasks_task_key index, and neither the tasks_task_key_default trigger
// nor its function.
func TestDropTasksTaskKey(t *testing.T) {
	_, dbURL := storetest.Open(t)
	var columns, indexes, triggers, functions int
	storetest.QueryRow(t, dbURL, `SELECT
			(SELECT count(*) FROM pg_attribute WHERE attrelid = 'tasks'::regclass
				AND attname = 'task_key' AND NOT attisdropped),
			(SELECT count(*) FROM pg_indexes WHERE indexname = 'tasks_task_key'),
			(SELECT count(*) FROM pg_trigger WHERE tgrelid = 'tasks'::regclass AND tgname = 'tasks_task_key_default'),
			(SELECT count(*) FROM pg_proc WHERE proname = 'tasks_task_key_default')`,
		nil, &columns, &indexes, &triggers, &functions)
	if columns != 0 || indexes != 0 || triggers != 0 || functions != 0 {
		t.Errorf("task_key columns %d, indexes %d, triggers %d, functions %d; want none",
			columns, indexes, triggers, functions)
	}
}

// TestDropTasksTaskKeyTitleOnlyAsk: after the drop, the title-only
// creation ask trigger finds its task by Gordon id, and marks the
// creation ask of a task created without a description.
func TestDropTasksTaskKeyTitleOnlyAsk(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := createAskTask(t, s, dbURL, "after-drop", "After drop", "", "ask")
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries
		(task_key, source, kind, author, detail, body, key)
		VALUES ($1, 'gordon', 'owner_message', 'eric', 'ask', 'After drop', $2)`, id, creationAskKey(id))
	assertEntryRef(t, dbURL, creationAskKey(id), "creation/title-only")
}
