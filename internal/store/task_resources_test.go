package store_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// syncRows syncs rows, failing the test on an error, and returns how
// many changed.
func syncRows(t *testing.T, s *store.Store, rows ...store.TaskRow) int {
	t.Helper()
	n, err := s.SyncTasks(ctx, rows, nil)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// resourcesOf reads task vikunjaID's row's choices, failing the test on
// an error.
func resourcesOf(t *testing.T, s *store.Store, vikunjaID int64) route.Resources {
	t.Helper()
	r, err := s.TaskResources(ctx, vikunjaID)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestSyncTasksFillsChoicesOnlyWhileUnset: a new row takes the sync's
// choices (none for empty ones, stored NULL); an existing row without a
// choice is filled by a later sync, which counts as a change; a choice
// the row has is never overwritten nor cleared by the sync, which then
// counts nothing.
func TestSyncTasksFillsChoicesOnlyWhileUnset(t *testing.T) {
	s, dbURL := storetest.Open(t)
	chosen, plain := taskRow(1, store.StatusBacklog), taskRow(2, store.StatusBacklog)
	chosen.Cores, chosen.Memory = "cores:8", "memory:16"
	syncRows(t, s, chosen, plain)
	if got := resourcesOf(t, s, 1); got != (route.Resources{Cores: "cores:8", Memory: "memory:16"}) {
		t.Fatalf("new row's choices %+v, want cores:8 memory:16", got)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE vikunja_id = 2 AND cores IS NULL AND memory IS NULL`); n != 1 {
		t.Fatalf("%d rows without choices stored NULL, want 1", n)
	}

	plain.Cores = "cores:4"
	if n := syncRows(t, s, plain); n != 1 {
		t.Fatalf("filling a choice changed %d rows, want 1", n)
	}
	if got := resourcesOf(t, s, 2); got != (route.Resources{Cores: "cores:4"}) {
		t.Fatalf("filled row's choices %+v, want cores:4 alone", got)
	}
	plain.Memory = "memory:16"
	if n := syncRows(t, s, plain); n != 1 {
		t.Fatalf("filling memory alone changed %d rows, want 1", n)
	}
	if got := resourcesOf(t, s, 2); got != (route.Resources{Cores: "cores:4", Memory: "memory:16"}) {
		t.Fatalf("filled row's choices %+v, want cores:4 memory:16", got)
	}

	// Gordon's choice (as the web app will set it), then labels that
	// say otherwise, then none at all.
	storetest.Exec(t, dbURL, `UPDATE tasks SET cores = 'cores:16' WHERE vikunja_id = 2`)
	for _, labels := range []route.Resources{{Cores: "cores:2", Memory: "memory:16"}, {}} {
		plain.Cores, plain.Memory = labels.Cores, labels.Memory
		syncRows(t, s, plain)
		if got := resourcesOf(t, s, 2); got.Cores != "cores:16" {
			t.Fatalf("after a sync of %+v: cores %q, want Gordon's cores:16 kept", labels, got.Cores)
		}
	}
	chosen.Cores, chosen.Memory = "", ""
	if n := syncRows(t, s, chosen); n != 0 {
		t.Fatalf("a sync without choices changed %d rows with choices, want 0", n)
	}
	if got := resourcesOf(t, s, 1); got != (route.Resources{Cores: "cores:8", Memory: "memory:16"}) {
		t.Fatalf("choices %+v after a sync without them, want cores:8 memory:16 kept", got)
	}
}

// TestTaskResourcesWithoutRow: a task without a row has no choices, and
// no error.
func TestTaskResourcesWithoutRow(t *testing.T) {
	s, _ := storetest.Open(t)
	if got := resourcesOf(t, s, 404); got != (route.Resources{}) {
		t.Fatalf("choices %+v, want none", got)
	}
}

// TestChoicesAreReadByLinkedTaskAndTaskView: a pull request's linked
// task and the web app's task view carry the row's choices; a row
// without them reads empty.
func TestChoicesAreReadByLinkedTaskAndTaskView(t *testing.T) {
	s, dbURL := storetest.Open(t)
	chosen := taskRow(1, store.StatusReview)
	chosen.Cores, chosen.Memory = "cores:8", "memory:16"
	syncRows(t, s, chosen, taskRow(2, store.StatusReview))
	want := route.Resources{Cores: "cores:8", Memory: "memory:16"}
	if lt, err := s.LinkedTask(ctx, 1, "gordon"); err != nil || lt.Resources != want {
		t.Fatalf("linked task %+v, %v; want choices %+v", lt, err, want)
	}
	if lt, err := s.LinkedTask(ctx, 2, "gordon"); err != nil || lt.Resources != (route.Resources{}) {
		t.Fatalf("linked task without choices %+v, %v", lt, err)
	}
	v, err := s.TaskView(ctx, gordonIDOf(t, dbURL, 1))
	if err != nil || v.Row.Cores != want.Cores || v.Row.Memory != want.Memory {
		t.Fatalf("task view %+v, %v; want choices %+v", v.Row, err, want)
	}
	v, err = s.TaskView(ctx, gordonIDOf(t, dbURL, 2))
	if err != nil || v.Row.Cores != "" || v.Row.Memory != "" {
		t.Fatalf("task view without choices %+v, %v", v.Row, err)
	}
}

// TestTaskChoicesRefuseEmptyNames: the columns hold a choice's name or
// NULL, never an empty name.
func TestTaskChoicesRefuseEmptyNames(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncRows(t, s, taskRow(1, store.StatusBacklog))
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, col := range []string{"cores", "memory"} {
		_, err := conn.Exec(ctx, `UPDATE tasks SET `+col+` = '' WHERE vikunja_id = 1`)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != checkViolation {
			t.Errorf("empty %s = %v, want a check violation", col, err)
		}
	}
}
