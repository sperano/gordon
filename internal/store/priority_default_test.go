package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// taskPriorityDefaultNormal is the migration giving every task a
// priority, normal by default.
const taskPriorityDefaultNormal = "202612290717_task_priority_default_normal.sql"

// storedPriorityOf is task id's tasks.priority as stored, "" for NULL.
func storedPriorityOf(t *testing.T, dbURL string, id int64) string {
	t.Helper()
	var p string
	storetest.QueryRow(t, dbURL, `SELECT coalesce(priority, '') FROM tasks WHERE id = $1`, []any{id}, &p)
	return p
}

// TestTaskPriorityDefaultNormalBackfills: the migration makes a task
// without a priority normal, keeps the others' and the legacy medium,
// and a row inserted afterwards without one is normal.
func TestTaskPriorityDefaultNormalBackfills(t *testing.T) {
	var none, low, medium int64
	_, _, dbURL := migratedBetween(t, taskPriorityDefaultNormal, "", func(dbURL string) {
		none = gordonOnly(t, dbURL, "None", "backlog")
		low = gordonOnly(t, dbURL, "Low", "backlog")
		medium = gordonOnly(t, dbURL, "Medium", "backlog")
		storetest.Exec(t, dbURL, `UPDATE tasks SET priority = 'low' WHERE id = $1`, low)
		storetest.Exec(t, dbURL, `UPDATE tasks SET priority = 'medium' WHERE id = $1`, medium)
	})
	later := gordonOnly(t, dbURL, "Later", "backlog")
	for id, want := range map[int64]string{none: "normal", low: "low", medium: "medium", later: "normal"} {
		if got := storedPriorityOf(t, dbURL, id); got != want {
			t.Errorf("task %d's stored priority %q, want %q", id, got, want)
		}
	}
}

// TestNullPriorityReadsAsNormal: a NULL priority, which a pod older than
// the default still writes during the rollout, reads as normal in the
// views and the MCP priorities, and setting normal writes it.
func TestNullPriorityReadsAsNormal(t *testing.T) {
	owner, web, dbURL := webStore(t)
	id := gordonID(t, owner, 105)
	storetest.Exec(t, dbURL, `UPDATE tasks SET priority = NULL WHERE id = $1`, id)
	if p := priorityOf(t, web, id); p != store.PriorityNormal {
		t.Fatalf("NULL reads %q, want normal", p)
	}
	got, err := owner.TaskPriorities(ctx, []int64{id, 999999})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[id] != store.PriorityNormal {
		t.Fatalf("TaskPriorities = %v, want only %d normal", got, id)
	}
	if changed, err := web.SetTaskPriority(ctx, id, store.PriorityNormal); err != nil || !changed {
		t.Fatalf("normal over NULL = %v, %v; want a change", changed, err)
	}
	if p := storedPriorityOf(t, dbURL, id); p != "normal" {
		t.Fatalf("stored %q, want normal", p)
	}
}

// TestCreateGordonTaskWritesNormal: a task created without a priority is
// stored normal, one created with a priority keeps it.
func TestCreateGordonTaskWritesNormal(t *testing.T) {
	s, dbURL := storetest.Open(t)
	plain := newGordon(t, s, "task:plain")
	low, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "task:low", Row: store.TaskRow{
		Project: "gordon", Title: "Low", Priority: store.PriorityLow}})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int64]string{plain: "normal", low: "low"} {
		if got := storedPriorityOf(t, dbURL, id); got != want {
			t.Errorf("task %d's stored priority %q, want %q", id, got, want)
		}
	}
}
