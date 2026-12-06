package store_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func taskRow(id int64, status store.TaskStatus) store.TaskRow {
	return store.TaskRow{VikunjaID: id, Project: "gordon", Title: "T", Status: status, Mode: store.ModeDo}
}

// relations reads every stored relation by Vikunja id, ordered.
func relations(t *testing.T, dbURL string) []store.TaskRelation {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `SELECT a.vikunja_id, r.kind, b.vikunja_id FROM task_relations r
		JOIN tasks a ON a.id = r.task_id JOIN tasks b ON b.id = r.other_id
		ORDER BY a.vikunja_id, r.kind, b.vikunja_id`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (store.TaskRelation, error) {
		var rel store.TaskRelation
		err := r.Scan(&rel.Task, &rel.Kind, &rel.Other)
		return rel, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// agentEffortNull reports whether a task row's agent and effort columns
// are NULL in the database (TaskByVikunjaID reads NULL as "").
func agentEffortNull(t *testing.T, dbURL string, vikunjaID int64) (agent, effort bool) {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if err := conn.QueryRow(ctx, `SELECT agent IS NULL, effort IS NULL FROM tasks WHERE vikunja_id = $1`, vikunjaID).
		Scan(&agent, &effort); err != nil {
		t.Fatal(err)
	}
	return agent, effort
}

// TestSyncTasksUpserts: a new row is inserted with NULL agent and effort
// for empty ones, the last row of a task wins, an unchanged row counts
// nothing and a changed one is rewritten.
func TestSyncTasksUpserts(t *testing.T) {
	s, dbURL := storetest.Open(t)
	full := store.TaskRow{VikunjaID: 1, Project: "gordon", Title: "Full", Status: store.StatusRunning,
		Mode: store.ModeDiscuss, Agent: "claude-opus", Effort: "high", Local: true, ManualSteps: true}
	if n, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(1, store.StatusBacklog), full, taskRow(2, store.StatusBacklog)}, nil); n != 2 || err != nil {
		t.Fatalf("SyncTasks = %d, %v; want the 2 tasks inserted", n, err)
	}
	if a, e := agentEffortNull(t, dbURL, 2); !a || !e {
		t.Fatalf("task 2 agent NULL %v, effort NULL %v; want both NULL", a, e)
	}
	if a, e := agentEffortNull(t, dbURL, 1); a || e {
		t.Fatalf("task 1 agent NULL %v, effort NULL %v; want both set", a, e)
	}
	if _, got, err := s.TaskByVikunjaID(ctx, 1); err != nil || got != full {
		t.Fatalf("task 1 = %+v, %v; want the last row %+v", got, err, full)
	}
	if n, err := s.SyncTasks(ctx, []store.TaskRow{full, taskRow(2, store.StatusBacklog)}, nil); n != 0 || err != nil {
		t.Fatalf("unchanged SyncTasks = %d, %v; want 0", n, err)
	}
	cleared := full
	cleared.Agent, cleared.Effort, cleared.Status = "", "", store.StatusDone
	if n, err := s.SyncTasks(ctx, []store.TaskRow{cleared}, nil); n != 1 || err != nil {
		t.Fatalf("changed SyncTasks = %d, %v; want 1", n, err)
	}
	if _, got, err := s.TaskByVikunjaID(ctx, 1); err != nil || got != cleared {
		t.Fatalf("task 1 = %+v, %v; want %+v", got, err, cleared)
	}
	if a, e := agentEffortNull(t, dbURL, 1); !a || !e {
		t.Fatalf("cleared task 1 agent NULL %v, effort NULL %v; want both NULL", a, e)
	}
	if _, _, err := s.TaskByVikunjaID(ctx, 3); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("missing task read = %v, want no rows", err)
	}
	if n, err := s.SyncTasks(ctx, nil, []store.TaskRelation{{Task: 1, Kind: store.RelationParent, Other: 2}}); n != 0 || err != nil {
		t.Fatalf("SyncTasks without rows = %d, %v", n, err)
	}
}

// TestSyncTasksRefusesBadFields: the schema refuses a status or mode
// outside its sets.
func TestSyncTasksRefusesBadFields(t *testing.T) {
	s, _ := storetest.Open(t)
	const checkViolation = "23514"
	for _, row := range []store.TaskRow{taskRow(1, "blocked"), {VikunjaID: 1, Project: "p", Status: store.StatusDone, Mode: "implement"}} {
		_, err := s.SyncTasks(ctx, []store.TaskRow{row}, nil)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != checkViolation {
			t.Errorf("SyncTasks(%+v) = %v, want a check violation", row, err)
		}
	}
}

// TestSyncTasksReplacesRelations: the relations given become the whole
// set touching the synced tasks: a relation that went is deleted, one
// naming a task without a row skipped, a related pair stored once, lower
// id first; relations not touching the synced tasks stay.
func TestSyncTasksReplacesRelations(t *testing.T) {
	s, dbURL := storetest.Open(t)
	all := []store.TaskRow{taskRow(1, store.StatusBacklog), taskRow(2, store.StatusBacklog),
		taskRow(3, store.StatusBacklog), taskRow(4, store.StatusBacklog), taskRow(5, store.StatusBacklog)}
	first := []store.TaskRelation{
		{Task: 1, Kind: store.RelationBlockedBy, Other: 3},
		{Task: 1, Kind: store.RelationParent, Other: 2},
		{Task: 4, Kind: store.RelationBlockedBy, Other: 5},
	}
	if _, err := s.SyncTasks(ctx, all, first); err != nil {
		t.Fatal(err)
	}
	if got := relations(t, dbURL); !reflect.DeepEqual(got, first) {
		t.Fatalf("relations %+v, want %+v", got, first)
	}
	second := []store.TaskRelation{
		{Task: 1, Kind: store.RelationParent, Other: 2},
		{Task: 2, Kind: store.RelationRelated, Other: 1},
		{Task: 1, Kind: store.RelationRelated, Other: 2},
		{Task: 1, Kind: store.RelationBlockedBy, Other: 99},
		{Task: 1, Kind: store.RelationBlockedBy, Other: 1},
	}
	if _, err := s.SyncTasks(ctx, all[:2], second); err != nil {
		t.Fatal(err)
	}
	want := []store.TaskRelation{
		{Task: 1, Kind: store.RelationParent, Other: 2},
		{Task: 1, Kind: store.RelationRelated, Other: 2},
		{Task: 4, Kind: store.RelationBlockedBy, Other: 5},
	}
	if got := relations(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("relations %+v, want %+v", got, want)
	}
}

// TestSyncTasksRemovesRelationsThroughTheOtherTask: a relation stored on
// an unsynced task whose other task is synced is deleted when the synced
// task's relations lack it; the unsynced task's other relations stay.
func TestSyncTasksRemovesRelationsThroughTheOtherTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	all := []store.TaskRow{taskRow(2, store.StatusBacklog), taskRow(4, store.StatusBacklog), taskRow(5, store.StatusBacklog)}
	first := []store.TaskRelation{
		{Task: 4, Kind: store.RelationBlockedBy, Other: 2},
		{Task: 4, Kind: store.RelationBlockedBy, Other: 5},
	}
	if _, err := s.SyncTasks(ctx, all, first); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncTasks(ctx, all[:1], nil); err != nil {
		t.Fatal(err)
	}
	want := []store.TaskRelation{{Task: 4, Kind: store.RelationBlockedBy, Other: 5}}
	if got := relations(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("relations %+v, want %+v", got, want)
	}
}

// TestWithTaskSyncPass: fn runs under the lock; while another session
// holds it, fn does not run and the pass reports false; fn's error is
// returned.
func TestWithTaskSyncPass(t *testing.T) {
	s, dbURL := storetest.Open(t)
	boom := errors.New("boom")
	ran, err := s.WithTaskSyncPass(ctx, func(context.Context) error { return boom })
	if !ran || !errors.Is(err, boom) {
		t.Fatalf("WithTaskSyncPass = %v, %v; want ran with fn's error", ran, err)
	}
	holder, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(ctx)
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_lock($1)", store.TaskPassLockKey); err != nil {
		t.Fatal(err)
	}
	called := false
	ran, err = s.WithTaskSyncPass(ctx, func(context.Context) error { called = true; return nil })
	if ran || err != nil || called {
		t.Fatalf("WithTaskSyncPass while held = %v, %v (fn called %v); want skipped", ran, err, called)
	}
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_unlock($1)", store.TaskPassLockKey); err != nil {
		t.Fatal(err)
	}
	ran, err = s.WithTaskSyncPass(ctx, func(context.Context) error { called = true; return nil })
	if !ran || err != nil || !called {
		t.Fatalf("WithTaskSyncPass after release = %v, %v (fn called %v); want ran", ran, err, called)
	}
}

func TestOpenAndCloseTasks(t *testing.T) {
	s, _ := storetest.Open(t)
	rows := []store.TaskRow{taskRow(3, store.StatusRunning), taskRow(1, store.StatusBacklog),
		taskRow(2, store.StatusDone), taskRow(4, store.StatusWontDo), taskRow(5, store.StatusWaitingOnYou)}
	if _, err := s.SyncTasks(ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := s.OpenTasks(ctx); err != nil || !reflect.DeepEqual(got, []int64{1, 3, 5}) {
		t.Fatalf("OpenTasks = %v, %v; want [1 3 5]", got, err)
	}
	if n, err := s.CloseTasks(ctx, []int64{3, 4, 99}, store.StatusWontDo); n != 1 || err != nil {
		t.Fatalf("CloseTasks = %d, %v; want only task 3 changed", n, err)
	}
	if _, got, _ := s.TaskByVikunjaID(ctx, 3); got.Status != store.StatusWontDo {
		t.Fatalf("task 3 status %q, want wont_do", got.Status)
	}
	if n, err := s.CloseTasks(ctx, nil, store.StatusDone); n != 0 || err != nil {
		t.Fatalf("CloseTasks of nothing = %d, %v", n, err)
	}
	if _, err := s.CloseTasks(ctx, []int64{1}, store.StatusRunning); err == nil ||
		err.Error() != `close tasks: "running" is not a closed status` {
		t.Fatalf("CloseTasks to running = %v, want refused", err)
	}
	if got, err := s.OpenTasks(ctx); err != nil || !reflect.DeepEqual(got, []int64{1, 5}) {
		t.Fatalf("OpenTasks = %v, %v; want [1 5]", got, err)
	}
}
