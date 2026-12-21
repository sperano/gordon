package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store/storetest"
)

// keyTasksByID is the migration re-keying every stored task reference by
// the task's Gordon id.
const keyTasksByID = "202612170633_key_tasks_by_id.sql"

// rekeyOffset is where the migration moves a key naming no task
// (rekey_offset()).
const rekeyOffset = int64(1) << 52

// The tasks the re-key test seeds, before the migration: imported task A
// (Gordon id 5, keyed by its former Vikunja id 1500), imported task B
// (Gordon id 1500, A's key, keyed 2000), and a task Gordon created, keyed
// by its Gordon id. Key 5, A's Gordon id, names no task: a run or a
// thread entry of a task never imported.
const (
	rekeyA, rekeyAKey = int64(5), int64(1500)
	rekeyB, rekeyBKey = int64(1500), int64(2000)
	rekeyGordon       = int64(1000001)
	rekeyOrphan       = int64(5)
)

const rekeySHA = "0123456789abcdef0123456789abcdef01234567"

// seedRekey writes the tasks and the rows keyed by their keys that the
// re-key test reads back.
func seedRekey(t *testing.T, dbURL string) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO tasks (id, task_key, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES ($1, $2, 'gordon', 'A', 'running', 'do'), ($3, $4, 'gordon', 'B', 'backlog', 'do'),
			($5, $5, 'gordon', 'G', 'backlog', 'do')`, rekeyA, rekeyAKey, rekeyB, rekeyBKey, rekeyGordon)
	storetest.Exec(t, dbURL, `UPDATE tasks SET create_key = 'subtask:1500/k1' WHERE id = $1`, rekeyGordon)
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, source, kind, key, ref) VALUES
		($1, 'gordon', 'owner_message', 'a', ''), ($2, 'gordon', 'owner_message', 'b', ''),
		($3, 'gordon', 'owner_message', 'g', ''), ($4, 'gordon', 'owner_message', 'orphan', ''),
		($1, 'gordon', 'subtask_event', 'sub', '2000')`, rekeyAKey, rekeyBKey, rekeyGordon, rekeyOrphan)
	storetest.Exec(t, dbURL, `INSERT INTO ntfy_sends (vikunja_id, head_sha, attempt) VALUES ($1, $3, 1), ($2, $3, 1)`,
		rekeyAKey, rekeyBKey, rekeySHA)
	storetest.Exec(t, dbURL, `INSERT INTO agent_subtasks (parent, key, batch, position, title, mode, state, subtask)
		VALUES ($1, 'k1', 'b1', 0, 'S', 'do', 'approved', $2)`, rekeyAKey, rekeyBKey)
	inbox := seedOldInbox(t, dbURL, "rekey/seed", "vikunja/task.updated", "done")
	seedRekeyInbox(t, dbURL)
	seedRekeyKeyTables(t, dbURL, inbox)
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, inbox_id, identity, profile, state, task) VALUES
		('run-a', 'task-implement', $1, '{"task_id": 1500, "gordon_task_id": 5}', '{}', 'submitting',
			'{"metadata": {"labels": {"vikunja.spe.quebec/task": "1500"}}, "spec": {"secret": "gordon-mcp-task-1500"}}'),
		('run-new', 'task-implement', $1, '{"task_id": 1500, "gordon_task_id": 5}', '{}', 'submitting',
			'{"metadata": {"labels": {"task.spe.quebec/task": "1500"}}, "spec": {"secret": "gordon-mcp-task-1500"}}'),
		('run-orphan', 'task-implement', $1, '{"task_id": 5}', '{}', 'finished', NULL),
		('run-pr', 'pr-review', $1, '{"task_id": 0}', '{}', 'finished', NULL)`, inbox)
	storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, value, detail, family, state) VALUES
		($1, 'pending', 'post-notice', 'task/1500', 'start', '', 'f', 'pending'),
		($1, 'done', 'post-notice', 'task/1500', 'start', '', 'f', 'done'),
		($1, 'relation', 'set-relation', 'task/2000', 'parent:1500', '', 'f', 'pending'),
		($1, 'ask', 'ask-session', 'kelos-session/ns/ask', '1500/web-k', '{"task": 1500, "text": "hi"}', 'f', 'pending'),
		($1, 'merge', 'merge-pull-request', 'github/o/r/pull/1', 'abc', '1500', 'f', 'running')`, inbox)
}

// seedRekeyInbox writes deliveries naming tasks by key: pending commands
// (a set-relation, a chained start, a create-task with a related task),
// a decided one, and a pending task update.
func seedRekeyInbox(t *testing.T, dbURL string) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO inbox (source, delivery_key, kind, body, state) VALUES
		('command', 'rekey/cmd', 'command/task', convert_to($1, 'UTF8'), 'pending'),
		('command', 'rekey/cmd-done', 'command/task', convert_to($1, 'UTF8'), 'done'),
		('command', 'rekey/cmd-start', 'command/task', convert_to($2, 'UTF8'), 'pending'),
		('command', 'rekey/cmd-new', 'command/task', convert_to($3, 'UTF8'), 'pending'),
		('task', 'rekey/update', 'task/updated', convert_to($4, 'UTF8'), 'pending')`,
		`{"key": "k", "name": "set-relation", "task": 1500, "relation": {"kind": "parent", "other_task": 2000}}`,
		`{"key": "k", "name": "start", "task": 1500, "chain": 2000}`,
		`{"key": "k", "name": "create-task", "project": "gordon", "new_task": {"title": "T", "relations": `+
			`[{"kind": "parent", "other_task": 2000}, {"kind": "related", "other_task": 1500}]}}`,
		`{"data": {"task": {"id": 1500, "project_id": 1}}, "event_name": "task.updated"}`)
}

// seedRekeyKeyTables writes one row under A's key and one under B's in
// each remaining table keyed by task.
func seedRekeyKeyTables(t *testing.T, dbURL string, inbox int64) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO task_pull_requests (repository, number, vikunja_id) VALUES
		('o/r', 1, $1), ('o/r', 2, $2)`, rekeyAKey, rekeyBKey)
	storetest.Exec(t, dbURL, `INSERT INTO pull_request_files (repository, number, vikunja_id) VALUES
		('o/r', 1, $1), ('o/r', 2, $2)`, rekeyAKey, rekeyBKey)
	storetest.Exec(t, dbURL, `INSERT INTO post_merge_steps (vikunja_id, position, recipe) VALUES
		($1, 1, 'dns'), ($2, 1, 'dns')`, rekeyAKey, rekeyBKey)
	storetest.Exec(t, dbURL, `INSERT INTO run_deliveries
		(run_name, inbox_id, vikunja_id, queued_run, queued_inbox, source, body) VALUES
		('run-a', $3, $1, 'q-a', $3, 'gordon', 'a'), ('run-b', $3, $2, 'q-b', $3, 'gordon', 'b')`,
		rekeyAKey, rekeyBKey, inbox)
	storetest.Exec(t, dbURL, `INSERT INTO run_streams (task_uid, run_name, vikunja_id) VALUES
		('a1', 'run-a', $1), ('b1', 'run-b', $2)`, rekeyAKey, rekeyBKey)
	storetest.Exec(t, dbURL, `INSERT INTO agent_sessions (task_uid, vikunja_id, run_name, session_id, body, bytes, sha256)
		VALUES ('a1', $1, 'run-a', gen_random_uuid(), '', 0, sha256('')),
			('b1', $2, 'run-b', gen_random_uuid(), '', 0, sha256(''))`, rekeyAKey, rekeyBKey)
	storetest.Exec(t, dbURL, `INSERT INTO subtask_wakes (parent, state, members, requests) VALUES
		($1, 'cancelled', '{1}', '{a}'), ($2, 'pending', '{1}', '{b}')`, rekeyAKey, rekeyBKey)
}

// rekeyKeyTables are the tables seedRekeyKeyTables writes, with their
// task column once every migration ran.
var rekeyKeyTables = []struct{ table, column string }{
	{"task_pull_requests", "task_key"},
	{"pull_request_files", "task_key"},
	{"post_merge_steps", "task_key"},
	{"run_deliveries", "task_key"},
	{"run_streams", "task_key"},
	{"agent_sessions", "task_key"},
	{"subtask_wakes", "parent"},
}

// TestKeyTasksByIDMigration: every stored key of an imported task becomes
// its Gordon id, a key that is another task's Gordon id included (task
// B's key moves to its id while A's moves into B's former key); a key
// naming no task moves out of every task's way; a task Gordon created
// keeps its rows; and every task's key is its id afterwards.
func TestKeyTasksByIDMigration(t *testing.T) {
	_, _, dbURL := migratedBetween(t, keyTasksByID, dropTasksTaskKey, func(dbURL string) { seedRekey(t, dbURL) })
	var stray int64
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM tasks WHERE task_key <> id`, nil, &stray)
	if stray != 0 {
		t.Errorf("%d tasks keyed by another value than their id", stray)
	}
	expectInt64s(t, dbURL, "thread a, b, g, orphan",
		`SELECT task_key FROM transcript_entries WHERE key IN ('a', 'b', 'g', 'orphan') ORDER BY key`,
		[]int64{rekeyA, rekeyB, rekeyGordon, rekeyOrphan + rekeyOffset})
	expectString(t, dbURL, "subtask event ref", `SELECT ref FROM transcript_entries WHERE key = 'sub'`, "1500")
	expectInt64s(t, dbURL, "ntfy sends", `SELECT task_key FROM ntfy_sends ORDER BY task_key`,
		[]int64{rekeyA, rekeyB})
	for _, kt := range rekeyKeyTables {
		expectInt64s(t, dbURL, kt.table, `SELECT `+kt.column+` FROM `+kt.table+` ORDER BY `+kt.column,
			[]int64{rekeyA, rekeyB})
	}
	expectString(t, dbURL, "agent subtask", `SELECT parent || '>' || subtask FROM agent_subtasks`, "5>1500")
	expectString(t, dbURL, "subtask create key", `SELECT create_key FROM tasks WHERE id = 1000001`, "subtask:5/k1")
	expectString(t, dbURL, "runs' tasks", `SELECT string_agg(name || '=' || (identity->>'task_id'), ',' ORDER BY name) FROM runs`,
		"run-a=5,run-new=5,run-orphan=4503599627370501,run-pr=0")
	expectString(t, dbURL, "unsubmitted Task, legacy label", `SELECT task::text FROM runs WHERE name = 'run-a'`,
		`{"spec": {"secret": "gordon-mcp-task-5"}, "metadata": {"labels": {"vikunja.spe.quebec/task": "5"}}}`)
	expectString(t, dbURL, "unsubmitted Task, new label", `SELECT task::text FROM runs WHERE name = 'run-new'`,
		`{"spec": {"secret": "gordon-mcp-task-5"}, "metadata": {"labels": {"task.spe.quebec/task": "5"}}}`)
	expectString(t, dbURL, "inbox", `SELECT string_agg(delivery_key || '=' || convert_from(body, 'UTF8'), ',' ORDER BY delivery_key)
		FROM inbox WHERE delivery_key LIKE 'rekey/%' AND delivery_key <> 'rekey/seed'`,
		`rekey/cmd={"key": "k", "name": "set-relation", "task": 5, "relation": {"kind": "parent", "other_task": 1500}},`+
			`rekey/cmd-done={"key": "k", "name": "set-relation", "task": 1500, "relation": {"kind": "parent", "other_task": 2000}},`+
			`rekey/cmd-new={"key": "k", "name": "create-task", "project": "gordon", "new_task": {"title": "T", "relations": `+
			`[{"kind": "parent", "other_task": 1500}, {"kind": "related", "other_task": 5}]}},`+
			`rekey/cmd-start={"key": "k", "name": "start", "task": 5, "chain": 1500},`+
			`rekey/update={"data": {"task": {"id": 5, "project_id": 1}}, "event_name": "task.updated"}`)
	expectString(t, dbURL, "actions", `SELECT string_agg(key || '=' || target || '|' || value || '|' || detail, ',' ORDER BY key)
		FROM actions WHERE key IN ('ask', 'done', 'merge', 'pending', 'relation')`,
		`ask=kelos-session/ns/ask|5/web-k|{"task": 5, "text": "hi"},done=task/1500|start|,`+
			`merge=github/o/r/pull/1|abc|5,pending=task/5|start|,relation=task/1500|parent:5|`)
}

// TestKeyTasksByIDTriggersWriteTheID: after the migration the triggers
// that write a task's thread or wakes name it by its Gordon id: a
// subtask's link event, a description edit, and the wake a closed parent
// cancels.
func TestKeyTasksByIDTriggersWriteTheID(t *testing.T) {
	_, _, dbURL := migratedFromBefore(t, keyTasksByID, func(dbURL string) { seedRekey(t, dbURL) })
	storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id) VALUES ($1, 'parent', $2)`,
		rekeyGordon, rekeyB)
	expectString(t, dbURL, "link event", `SELECT task_key || ':' || ref FROM transcript_entries
		WHERE kind = 'subtask_event' AND detail = 'added'`, "1500:1000001")
	storetest.Exec(t, dbURL, `UPDATE tasks SET description = 'd', description_edited_at = now(), description_edited_by = 'eric'
		WHERE id = $1`, rekeyA)
	expectInt64s(t, dbURL, "edit entry", `SELECT task_key FROM transcript_entries WHERE detail = 'edit-description'`,
		[]int64{rekeyA})
	storetest.Exec(t, dbURL, `INSERT INTO subtask_wakes (parent, state, members, requests) VALUES ($1, 'pending', '{1}', '{r}')`,
		rekeyA)
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'done' WHERE id = $1`, rekeyA)
	expectString(t, dbURL, "wake", `SELECT state FROM subtask_wakes WHERE parent = $1`, "cancelled", rekeyA)
}

// expectInt64s checks that query's single bigint column is want, in order.
func expectInt64s(t *testing.T, dbURL, what, query string, want []int64) {
	t.Helper()
	var got []int64
	storetest.QueryRow(t, dbURL, `SELECT coalesce(array_agg(v ORDER BY n), '{}')
		FROM (SELECT v, row_number() OVER () AS n FROM (`+query+`) o(v)) q`, nil, &got)
	if len(got) != len(want) {
		t.Fatalf("%s: %v, want %v", what, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s: %v, want %v", what, got, want)
		}
	}
}

// expectString checks that query's single text value is want.
func expectString(t *testing.T, dbURL, what, query, want string, args ...any) {
	t.Helper()
	var got string
	storetest.QueryRow(t, dbURL, query, args, &got)
	if got != want {
		t.Errorf("%s: %q, want %q", what, got, want)
	}
}
