package worker

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// seedTask inserts the row of the task keyed key in project, with title
// and status, in mode do.
func seedTask(t *testing.T, e *env, key int64, project, title string, status store.TaskStatus) {
	t.Helper()
	storetest.Exec(t, e.dbURL, `INSERT INTO tasks (task_key, project, title, status, mode)
		VALUES ($1, $2, $3, $4, 'do') ON CONFLICT (task_key) DO NOTHING`, key, project, title, string(status))
}

// seedRelation stores relation kind from the task keyed task to the one
// keyed other, both of which have a row.
func seedRelation(t *testing.T, e *env, task int64, kind store.RelationKind, other int64) {
	t.Helper()
	storetest.Exec(t, e.dbURL, `INSERT INTO task_relations (task_id, kind, other_id)
		SELECT a.id, $3, b.id FROM tasks a, tasks b WHERE a.task_key = $1 AND b.task_key = $2`, task, other, string(kind))
}
