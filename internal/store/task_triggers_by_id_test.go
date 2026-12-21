package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store/storetest"
)

// taskTriggersByID is the migration pointing the task triggers at the
// task_key columns by Gordon id.
const taskTriggersByID = "202612170832_task_triggers_by_id.sql"

// The tasks TestTaskTriggersByID seeds on a fully migrated database: a
// parent and a child, each with a task_key that is neither its own id
// nor another task's, so a trigger reading tasks.task_key writes a key
// no task's id is.
const (
	triggerParent, triggerParentKey = int64(7001), int64(9001)
	triggerChild, triggerChildKey   = int64(7002), int64(9002)
)

// TestTaskTriggersByID: on a fresh database, which applies
// 202612170749_task_key_not_null after 202612170633_key_tasks_by_id,
// the triggers writing a task's thread or snooze write and read its
// Gordon id in the task_key columns, never tasks.task_key: a subtask's
// link event, a description edit, and the snooze an owner message ends.
func TestTaskTriggersByID(t *testing.T) {
	_, _, dbURL := migratedBetween(t, taskTriggersByID, dropTasksTaskKey, func(string) {})
	storetest.Exec(t, dbURL, `INSERT INTO tasks (id, task_key, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES ($1, $2, 'gordon', 'P', 'backlog', 'do'), ($3, $4, 'gordon', 'C', 'backlog', 'do')`,
		triggerParent, triggerParentKey, triggerChild, triggerChildKey)

	storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id) VALUES ($1, 'parent', $2)`,
		triggerChild, triggerParent)
	expectString(t, dbURL, "link event", `SELECT task_key || ':' || ref FROM transcript_entries
		WHERE kind = 'subtask_event' AND detail = 'added'`, "7001:7002")

	storetest.Exec(t, dbURL, `UPDATE tasks SET description = 'd', description_edited_at = now(), description_edited_by = 'eric'
		WHERE id = $1`, triggerChild)
	expectInt64s(t, dbURL, "edit entry", `SELECT task_key FROM transcript_entries WHERE detail = 'edit-description'`,
		[]int64{triggerChild})

	storetest.Exec(t, dbURL, `UPDATE tasks SET snoozed_until = 'infinity' WHERE id = $1`, triggerParent)
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (task_key, source, kind, key) VALUES ($1, 'gordon', 'owner_message', 'm')`,
		triggerParent)
	expectString(t, dbURL, "snooze", `SELECT coalesce(snoozed_until::text, 'cleared') FROM tasks WHERE id = $1`,
		"cleared", triggerParent)
}
