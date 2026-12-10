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
// 0026_gordon_attachments.
const taskSnoozeV2Version = 25

// TestGordonAttachmentsMigrateOverVikunjaOnes: a database at 0025 holding
// an imported attachment applies 0026 and reads it back as it was; then
// a row is refused without either a Vikunja attachment or an upload, and
// with a source path but no Vikunja attachment.
func TestGordonAttachmentsMigrateOverVikunjaOnes(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, taskSnoozeV2Version); err != nil {
		t.Fatal(err)
	}
	task := uploadTaskRow(t, s, uploadTask)
	storetest.Exec(t, dbURL, `INSERT INTO task_attachments
		(vikunja_id, task_id, file_name, size, created_at, source_path, missing)
		VALUES (77, $1, 'old.png', 3, now(), '/tasks/640/attachments/77', 'not_found')`, task)
	latest := store.LatestVersions()
	if n, err := s.Migrate(ctx); n != latest.V2-taskSnoozeV2Version || err != nil {
		t.Fatalf("Migrate = %d, %v; want the %d v2 migrations after %04d", n, err, latest.V2-taskSnoozeV2Version,
			taskSnoozeV2Version)
	}
	list, err := s.TaskAttachments(ctx, task)
	if err != nil || len(list) != 1 || list[0].VikunjaID != 77 || list[0].Missing != store.MissingGone {
		t.Fatalf("TaskAttachments = %+v, %v; want Vikunja attachment 77 as it was", list, err)
	}
	for name, q := range map[string]string{
		"no origin": `INSERT INTO task_attachments (task_id, file_name, size, created_at, source_path, bytes, sha256)
			VALUES ($1, 'a.png', 1, now(), '', 1, sha256('a'))`,
		"a source path without Vikunja": `INSERT INTO task_attachments
			(task_id, upload_id, file_name, size, created_at, source_path, bytes, sha256)
			SELECT $1, id, 'a.png', 1, now(), '/tasks/1/attachments/2', 1, sha256('a') FROM uploads LIMIT 1`,
	} {
		if _, err := s.StoreUpload(ctx, "a.png", "image/png", "", []byte("a")); err != nil {
			t.Fatal(err)
		}
		if err := execErr(dbURL, q, task); !isCheckViolation(err) {
			t.Errorf("%s: %v, want a check violation", name, err)
		}
	}
}

// execErr runs sql on dbURL and answers its error.
func execErr(dbURL, sql string, args ...any) error {
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, sql, args...)
	return err
}

// isCheckViolation reports err a CHECK constraint failure.
func isCheckViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == checkViolation
}
