package store_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// taskPriorityNormal is the migration renaming the medium priority
// normal.
const taskPriorityNormal = "202612212030_task_priority_normal.sql"

// TestTaskPriorityNormalKeepsMedium: the migration leaves a medium task
// medium, which a pod older than it still reads during the rollout, and
// reads it as normal; the others keep theirs, and the column takes normal
// afterwards.
func TestTaskPriorityNormalKeepsMedium(t *testing.T) {
	var medium, high, normal int64
	s, conn, _ := migratedBetween(t, taskPriorityNormal, "", func(dbURL string) {
		medium = gordonOnly(t, dbURL, "Medium", "backlog")
		high = gordonOnly(t, dbURL, "High", "backlog")
		normal = gordonOnly(t, dbURL, "Normal", "backlog")
		storetest.Exec(t, dbURL, `UPDATE tasks SET priority = 'medium' WHERE id = $1`, medium)
		storetest.Exec(t, dbURL, `UPDATE tasks SET priority = 'high' WHERE id = $1`, high)
	})
	for id, want := range map[int64]string{medium: "medium", high: "high"} {
		var got string
		if err := conn.QueryRow(ctx, `SELECT priority FROM tasks WHERE id = $1`, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("task %d's stored priority %q, want %q", id, got, want)
		}
	}
	if p := priorityOf(t, s, medium); p != store.PriorityNormal {
		t.Errorf("migrated medium reads %q, want normal", p)
	}
	if changed, err := s.SetTaskPriority(ctx, normal, store.PriorityNormal); err != nil || !changed {
		t.Fatalf("set normal = %v, %v; want a change", changed, err)
	}
	if p := priorityOf(t, s, normal); p != store.PriorityNormal {
		t.Fatalf("priority %q, want normal", p)
	}
}

// TestLegacyMediumReadsAsNormal: medium, which a pod older than the
// rename still writes during the rollout, is accepted by the column and
// read as normal.
func TestLegacyMediumReadsAsNormal(t *testing.T) {
	owner, web, dbURL := webStore(t)
	id := gordonID(t, owner, 101)
	storetest.Exec(t, dbURL, `UPDATE tasks SET priority = 'medium' WHERE id = $1`, id)
	if p := priorityOf(t, web, id); p != store.PriorityNormal {
		t.Fatalf("legacy medium reads %q, want normal", p)
	}
}

// TestSetTaskPriorityRefusesMedium: the store no longer writes medium.
func TestSetTaskPriorityRefusesMedium(t *testing.T) {
	owner, web, _ := webStore(t)
	id := gordonID(t, owner, 102)
	_, err := web.SetTaskPriority(ctx, id, "medium")
	if !errors.Is(err, store.ErrBadPriority) {
		t.Fatalf("medium: %v, want ErrBadPriority", err)
	}
	if got, want := err.Error(), "priority must be low, normal, high or urgent"; got != want {
		t.Fatalf("medium's error %q, want %q", got, want)
	}
	if p := priorityOf(t, owner, id); p != store.PriorityNone {
		t.Fatalf("refused task's priority %q, want none", p)
	}
}
