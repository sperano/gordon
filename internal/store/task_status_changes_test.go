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
	if err := ws.ChangeRunStatus(ctx, "", 0, route.StatusChange{TaskID: id, Status: route.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	var running, runningBy time.Time
	storetest.QueryRow(t, dbURL, `SELECT updated_at, clock_timestamp() FROM tasks WHERE id = $1`, []any{id},
		&running, &runningBy)
	if err := ws.ChangeRunStatus(ctx, "", 0, route.StatusChange{TaskID: id, Status: route.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET title = 'Renamed', status = status WHERE id = $1`, id)
	if err := ws.CloseGordonTask(ctx, id); err != nil {
		t.Fatal(err)
	}
	var closed, closedBy time.Time
	storetest.QueryRow(t, dbURL, `SELECT updated_at, clock_timestamp() FROM tasks WHERE id = $1`, []any{id},
		&closed, &closedBy)
	got := statusChanges(t, dbURL, id)
	// A write's change lies between its transaction's start (the row's
	// updated_at) and a clock read after the write committed: its time
	// is when it wrote the row.
	bounds := []struct {
		change     int
		start, end time.Time
	}{{1, running, runningBy}, {2, closed, closedBy}}
	for _, b := range bounds {
		if b.change < len(got) && (got[b.change].At.Before(b.start) || got[b.change].At.After(b.end)) {
			t.Errorf("change %d at %v, outside its write's window [%v, %v]", b.change, got[b.change].At, b.start, b.end)
		}
	}
	if len(got) == 3 {
		got[1].At, got[2].At = running, closed
	}
	want := []statusChange{{To: "backlog", At: created}, {From: "backlog", To: "running", At: running},
		{From: "running", To: "done", At: closed}}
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

// TestTaskStatusChangesAreTimedAtTheWrite: two status writes in one
// transaction get the times they wrote the rows, the later one later,
// not both the transaction's start; so a transaction that waited on
// another's row lock sorts its change after the other's.
func TestTaskStatusChangesAreTimedAtTheWrite(t *testing.T) {
	_, dbURL := storetest.Open(t)
	id := usageTask(t, dbURL, "gordon", "do", "backlog", time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), false)
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	for _, status := range []string{"queued", "running"} {
		if _, err := tx.Exec(ctx, `UPDATE tasks SET status = $2 WHERE id = $1`, id, status); err != nil {
			t.Fatal(err)
		}
	}
	var start time.Time
	if err := tx.QueryRow(ctx, `SELECT now()`).Scan(&start); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	got := statusChanges(t, dbURL, id)
	if len(got) != 3 || got[1].To != "queued" || got[2].To != "running" {
		t.Fatalf("changes = %+v, want backlog, queued, running", got)
	}
	if !got[1].At.After(start) || !got[2].At.After(got[1].At) {
		t.Fatalf("queued at %v, running at %v: want each after the one before, from the transaction's start %v",
			got[1].At, got[2].At, start)
	}
}
