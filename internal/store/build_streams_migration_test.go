package store_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// validateBuildStreamsCheckV2Version is v2 0032, the last migration
// before the build streams' index.
const validateBuildStreamsCheckV2Version = 32

// TestMigrateBuildStreamsIndexLockTimeout: while another transaction
// writes to run_streams, 0033 gives up on CREATE INDEX's SHARE lock with
// lock_not_available instead of waiting, and applies nothing; once the
// writer ends, it applies.
func TestMigrateBuildStreamsIndexLockTimeout(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, validateBuildStreamsCheckV2Version); err != nil {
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
	if _, err := tx.Exec(ctx, `LOCK TABLE run_streams IN ROW EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	n, err := s.Migrate(ctx)
	var pgErr *pgconn.PgError
	if n != 0 || !errors.As(err, &pgErr) || pgErr.Code != lockNotAvailable {
		t.Fatalf("Migrate under a writer = %d, %v; want 0, lock_not_available", n, err)
	}
	var indexes int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM pg_indexes WHERE indexname = 'run_streams_build'`, nil, &indexes)
	if indexes != 0 {
		t.Fatalf("run_streams_build exists after the failed migration")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	latest := store.LatestVersions()
	want := latest.V2 - validateBuildStreamsCheckV2Version
	if n, err := s.Migrate(ctx); n != want || err != nil {
		t.Fatalf("Migrate after the writer = %d, %v; want %d", n, err, want)
	}
}
