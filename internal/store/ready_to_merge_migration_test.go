package store_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// ntfySendsV2Version is v2 0024_ntfy_sends, the last migration before
// the ready-to-merge status.
const ntfySendsV2Version = 24

// TestMigrateReadyToMergeAfterNtfySends: a database migrated through
// 0024 refuses a ready_to_merge row; 0025 and 0026 on top accept it,
// keep the rows it held, and still refuse a status no task has.
func TestMigrateReadyToMergeAfterNtfySends(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, ntfySendsV2Version); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO tasks (vikunja_id, project, title, status, mode)
		VALUES (42, 'gordon', 'T', 'review', 'do')`)
	readyToMerge := `UPDATE tasks SET status = 'ready_to_merge' WHERE vikunja_id = 42`
	if err := execErr(dbURL, readyToMerge); !violatesCheck(err) {
		t.Fatalf("ready_to_merge at 0024: %v, want a check violation", err)
	}
	latest := store.LatestVersions()
	if n, err := s.Migrate(ctx); n != latest.V2-ntfySendsV2Version || err != nil {
		t.Fatalf("Migrate = %d, %v; want the %d v2 migrations after 0024", n, err, latest.V2-ntfySendsV2Version)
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

// execErr runs sql on the database at dbURL and returns its error.
func execErr(dbURL, sql string) error {
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, sql)
	return err
}

// violatesCheck reports a CHECK constraint violation.
func violatesCheck(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == checkViolation
}
