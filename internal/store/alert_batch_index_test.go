package store_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func TestAlertBatchCauseIndexLockTimeoutCanRetry(t *testing.T) {
	const migration = "202612200427_alert_batch_cause_index.sql"
	const lockNotAvailable = "55P03"
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, migration); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `LOCK TABLE alert_batches IN ROW EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	_, err = s.Migrate(ctx)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != lockNotAvailable {
		t.Fatalf("migration = %v, want lock_not_available", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var valid bool
	storetest.QueryRow(t, dbURL, `SELECT indisvalid FROM pg_index WHERE indexrelid = 'alert_batches_causes'::regclass`, nil, &valid)
	if !valid {
		t.Fatal("retried index is invalid")
	}
}
