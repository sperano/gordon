package store_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store/storetest"
)

// statusChange is a recorded change, from "" for a creation's.
type statusChange struct {
	From, To string
	At       time.Time
}

func statusChanges(t *testing.T, dbURL string, task int64) []statusChange {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	rows, err := conn.Query(ctx, `SELECT coalesce(from_status, ''), to_status, at FROM task_status_changes
		WHERE task_id = $1 ORDER BY id`, task)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (statusChange, error) {
		var c statusChange
		return c, r.Scan(&c.From, &c.To, &c.At)
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// TestTaskStatusChangesRecordEveryStatusWrite: a task's creation records
// its first status at its creation time, and each write that changes
// its status (a run's status change, a close) records the old and new
// status at the time it wrote the row; a write that leaves the status
// as it was (the same status again, another column) records nothing.
// The worker, which writes the statuses, needs no right on the history.
func TestTaskStatusChangesRecordEveryStatusWrite(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	created := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	id := usageTask(t, dbURL, "gordon", "do", "backlog", created, false)
	ws := workerStore(t, owner, dbURL)
	if err := ws.ChangeRunStatus(ctx, 0, route.StatusChange{TaskID: id, Status: route.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	var running time.Time
	storetest.QueryRow(t, dbURL, `SELECT updated_at FROM tasks WHERE id = $1`, []any{id}, &running)
	if err := ws.ChangeRunStatus(ctx, 0, route.StatusChange{TaskID: id, Status: route.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET title = 'Renamed', status = status WHERE id = $1`, id)
	if err := ws.CloseGordonTask(ctx, id); err != nil {
		t.Fatal(err)
	}
	var closed time.Time
	storetest.QueryRow(t, dbURL, `SELECT updated_at FROM tasks WHERE id = $1`, []any{id}, &closed)
	want := []statusChange{{To: "backlog", At: created}, {From: "backlog", To: "running", At: running},
		{From: "running", To: "done", At: closed}}
	got := statusChanges(t, dbURL, id)
	for i := range got {
		got[i].At = got[i].At.UTC()
	}
	for i := range want {
		want[i].At = want[i].At.UTC()
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("changes = %+v, want %+v", got, want)
	}
}
