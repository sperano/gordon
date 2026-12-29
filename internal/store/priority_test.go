package store_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// priorityOf reads Gordon task id's priority through TaskView.
func priorityOf(t *testing.T, s *store.Store, id int64) store.TaskPriority {
	t.Helper()
	v, err := s.TaskView(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return v.Priority
}

// TestSetTaskPriority: a new task is normal, the web role sets every
// other priority, and setting the one the task has changes nothing.
func TestSetTaskPriority(t *testing.T) {
	owner, web, _ := webStore(t)
	id := gordonID(t, owner, 101)
	if p := priorityOf(t, web, id); p != store.PriorityNormal {
		t.Fatalf("new task's priority %q, want normal", p)
	}
	if changed, err := web.SetTaskPriority(ctx, id, store.PriorityNormal); err != nil || changed {
		t.Fatalf("normal on a new task = %v, %v; want no change", changed, err)
	}
	for _, p := range []store.TaskPriority{store.PriorityLow, store.PriorityHigh, store.PriorityUrgent} {
		changed, err := web.SetTaskPriority(ctx, id, p)
		if err != nil || !changed {
			t.Fatalf("set %q = %v, %v; want a change", p, changed, err)
		}
		if got := priorityOf(t, web, id); got != p {
			t.Fatalf("priority %q after setting %q", got, p)
		}
	}
	if _, err := web.SetTaskPriority(ctx, id, store.PriorityHigh); err != nil {
		t.Fatal(err)
	}
	if changed, err := web.SetTaskPriority(ctx, id, store.PriorityHigh); err != nil || changed {
		t.Fatalf("high again = %v, %v; want no change", changed, err)
	}
}

// TestTaskPriorityOutlivesTheSync: the task seed, which rewrites a
// row, keeps its priority, and the task lists read it.
func TestTaskPriorityOutlivesTheSync(t *testing.T) {
	owner, web, _ := webStore(t)
	id := gordonID(t, owner, 102)
	if _, err := web.SetTaskPriority(ctx, id, store.PriorityUrgent); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SeedTasks(ctx, []store.TaskRow{taskRow(102, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	views, _, err := web.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]store.TaskPriority{}
	for _, v := range views {
		got[v.Row.ID] = v.Priority
	}
	if got[102] != store.PriorityUrgent || got[101] != store.PriorityNormal {
		t.Fatalf("listed priorities %v, want 102 urgent and 101 normal", got)
	}
}

// TestSetTaskPriorityRefusals: a priority that is none of the four (no
// priority at all included), an archived task and a missing one are
// refused, and the row is unchanged.
func TestSetTaskPriorityRefusals(t *testing.T) {
	owner, web, dbURL := webStore(t)
	id := gordonID(t, owner, 103)
	if _, err := web.SetTaskPriority(ctx, id, store.PriorityHigh); err != nil {
		t.Fatal(err)
	}
	for _, p := range []store.TaskPriority{"critical", "", "none"} {
		if _, err := web.SetTaskPriority(ctx, id, p); !errors.Is(err, store.ErrBadPriority) {
			t.Fatalf("%q: %v, want ErrBadPriority", p, err)
		}
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE id = $1`, id)
	if _, err := web.SetTaskPriority(ctx, id, store.PriorityLow); !errors.Is(err, store.ErrTaskArchived) {
		t.Fatalf("archived: %v, want ErrTaskArchived", err)
	}
	if p := priorityOf(t, owner, id); p != store.PriorityHigh {
		t.Fatalf("refused task's priority %q, want high", p)
	}
	if _, err := web.SetTaskPriority(ctx, 999999, store.PriorityLow); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("no task: %v, want ErrNoTask", err)
	}
}

// TestSetTaskPriorityOfAGordonOnlyTask: a task only Gordon holds is
// normal and takes another priority too.
func TestSetTaskPriorityOfAGordonOnlyTask(t *testing.T) {
	_, web, dbURL := webStore(t)
	id := gordonOnly(t, dbURL, "Gordon only", "backlog")
	if p := priorityOf(t, web, id); p != store.PriorityNormal {
		t.Fatalf("new priority %q, want normal", p)
	}
	if changed, err := web.SetTaskPriority(ctx, id, store.PriorityUrgent); err != nil || !changed {
		t.Fatalf("set = %v, %v; want a change", changed, err)
	}
	if p := priorityOf(t, web, id); p != store.PriorityUrgent {
		t.Fatalf("priority %q, want urgent", p)
	}
}

// TestTaskPriorityColumnChecksItsValues: the column itself refuses a
// value that is none of the four priorities.
func TestTaskPriorityColumnChecksItsValues(t *testing.T) {
	owner, _, dbURL := webStore(t)
	id := gordonID(t, owner, 104)
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `UPDATE tasks SET priority = 'critical' WHERE id = $1`, id)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != checkViolation {
		t.Fatalf("priority critical = %v, want a check violation", err)
	}
}

// TestWebRoleWritesThePriority: the web role's grant covers the priority
// column directly, and still no other column beside it.
func TestWebRoleWritesThePriority(t *testing.T) {
	_, _, dbURL, name := webRole(t)
	conn := roleConn(t, dbURL, name)
	if _, err := conn.Exec(ctx, `UPDATE tasks SET priority = 'low', updated_at = now()`); err != nil {
		t.Fatalf("web priority update: %v", err)
	}
	if _, err := conn.Exec(ctx, `UPDATE tasks SET priority = 'low', effort = 'high'`); !denied(err) {
		t.Fatalf("web priority and effort update = %v, want permission denied", err)
	}
}
