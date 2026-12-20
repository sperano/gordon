package worker

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// seedTask inserts the row of task id in project, with title and status,
// in mode do.
func seedTask(t *testing.T, e *env, id int64, project, title string, status store.TaskStatus) {
	t.Helper()
	storetest.Exec(t, e.dbURL, `INSERT INTO tasks (id, task_key, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES ($1, $1::bigint + $5::bigint, $2, $3, $4, 'do') ON CONFLICT (id) DO NOTHING`,
		id, project, title, string(status), storetest.StaleTaskKeyOffset)
}

// seedRelation stores relation kind from task to other, both of which
// have a row.
func seedRelation(t *testing.T, e *env, task int64, kind store.RelationKind, other int64) {
	t.Helper()
	storetest.Exec(t, e.dbURL, `INSERT INTO task_relations (task_id, kind, other_id)
		SELECT a.id, $3, b.id FROM tasks a, tasks b WHERE a.id = $1 AND b.id = $2`, task, other, string(kind))
}
