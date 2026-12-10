package store_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// taskSnoozeV2Version is v2 0025_task_snooze, the last migration before
// the ready-to-merge status.
const taskSnoozeV2Version = 25

// TestMigrateReadyToMergeAfterTaskSnooze: a database migrated through
// 0025 refuses a ready_to_merge row; 0026 and 0027 on top accept it,
// keep the rows it held, and still refuse a status no task has.
func TestMigrateReadyToMergeAfterTaskSnooze(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, taskSnoozeV2Version); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO tasks (vikunja_id, project, title, status, mode)
		VALUES (42, 'gordon', 'T', 'review', 'do')`)
	readyToMerge := `UPDATE tasks SET status = 'ready_to_merge' WHERE vikunja_id = 42`
	if err := execErr(dbURL, readyToMerge); !violatesCheck(err) {
		t.Fatalf("ready_to_merge at 0025: %v, want a check violation", err)
	}
	latest := store.LatestVersions()
	if n, err := s.Migrate(ctx); n != latest.V2-taskSnoozeV2Version || err != nil {
		t.Fatalf("Migrate = %d, %v; want the %d v2 migrations after 0025", n, err, latest.V2-taskSnoozeV2Version)
	}
	var status string
	storetest.QueryRow(t, dbURL, `SELECT status FROM tasks WHERE vikunja_id = 42`, nil, &status)
	if status != "review" {
		t.Fatalf("status after the migration %q, want review", status)
	}
	storetest.Exec(t, dbURL, readyToMerge)
	var validated bool
	storetest.QueryRow(t, dbURL, `SELECT convalidated FROM pg_constraint WHERE conname = 'tasks_status_check'`, nil, &validated)
	if !validated {
		t.Error("tasks_status_check not validated")
	}
	if err := execErr(dbURL, `UPDATE tasks SET status = 'ready' WHERE vikunja_id = 42`); !violatesCheck(err) {
		t.Errorf("unknown status: %v, want a check violation", err)
	}
}

// TestMigrateReadyToMergeLockTimeout: while another transaction holds a
// lock on tasks, 0026 gives up on its ACCESS EXCLUSIVE lock with
// lock_not_available instead of waiting, and applies nothing.
func TestMigrateReadyToMergeLockTimeout(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, taskSnoozeV2Version); err != nil {
		t.Fatal(err)
	}
	holder, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(ctx)
	tx, err := holder.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // the test ends the transaction either way
	if _, err := tx.Exec(ctx, `LOCK TABLE tasks IN ACCESS SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	n, err := s.Migrate(ctx)
	var pgErr *pgconn.PgError
	if n != 0 || !errors.As(err, &pgErr) || pgErr.Code != lockNotAvailable {
		t.Fatalf("Migrate under a held lock = %d, %v; want 0, lock_not_available", n, err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	latest := store.LatestVersions()
	if n, err := s.Migrate(ctx); n != latest.V2-taskSnoozeV2Version || err != nil {
		t.Fatalf("Migrate after the lock = %d, %v; want %d", n, err, latest.V2-taskSnoozeV2Version)
	}
}

// execErr runs sql with args on the database at dbURL and returns its
// error.
func execErr(dbURL, sql string, args ...any) error {
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, sql, args...)
	return err
}

// violatesCheck reports a CHECK constraint violation.
func violatesCheck(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == checkViolation
}
