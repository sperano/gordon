package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// SearchIndex is the trigram index on tasks.search_text that serves
// SearchTasks' word conditions.
const SearchIndex = "tasks_search_trgm"

// searchExtension is the extension SearchIndex's operator class comes
// from.
const searchExtension = "pg_trgm"

// searchIndexLockTimeout bounds the wait for the lock building
// SearchIndex takes on tasks: it gives up rather than queue writers
// behind it, and the next migrate run retries.
const searchIndexLockTimeout = "500ms"

// SQLSTATEs a CREATE EXTENSION the database cannot honour fails with:
// the role may not create it (it lacks CREATE on the database), or the
// server lacks its files.
const (
	insufficientPrivilege = "42501"
	undefinedFile         = "58P01"
)

// ensureSearchIndex creates searchExtension when the role may and it is
// missing, then SearchIndex when the extension is there and the index is
// not; without the extension it leaves search unindexed (SearchTasks
// still answers, scanning the stored text). It runs after the migrations,
// under their lock, on every migrate run: a deployment that installs the
// extension later (as the database's owner) gets the index on its next
// run.
func ensureSearchIndex(ctx context.Context, conn *pgx.Conn) error {
	if _, err := conn.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS "+searchExtension); err != nil && !extensionRefused(err) {
		return fmt.Errorf("create extension %s: %w", searchExtension, err)
	}
	var installed, indexed bool
	err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = $1),
		to_regclass($2) IS NOT NULL`, searchExtension, SearchIndex).Scan(&installed, &indexed)
	if err != nil || !installed || indexed {
		return err
	}
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '"+searchIndexLockTimeout+"'"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "CREATE INDEX IF NOT EXISTS "+SearchIndex+" ON tasks USING gin (search_text gin_trgm_ops)")
		if err != nil {
			return fmt.Errorf("create index %s: %w", SearchIndex, err)
		}
		return nil
	})
}

// extensionRefused reports whether err is a CREATE EXTENSION the
// database cannot honour (insufficientPrivilege, undefinedFile).
func extensionRefused(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == insufficientPrivilege || pgErr.Code == undefinedFile)
}

// SearchIndexed reports whether SearchIndex exists: false when the
// database lacks searchExtension.
func (s *Store) SearchIndexed(ctx context.Context) (bool, error) {
	var indexed bool
	err := s.pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", SearchIndex).Scan(&indexed)
	return indexed, err
}
