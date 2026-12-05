package store

import "context"

// MigrationLockKey exposes the advisory lock key to the external tests.
const MigrationLockKey = migrationLockKey

// MigrateTo applies the migrations up to version, for the tests of a
// later migration's effect on rows of an earlier schema.
func (s *Store) MigrateTo(ctx context.Context, version int) error {
	ms, err := loadMigrations()
	if err != nil {
		return err
	}
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, createVersions); err != nil {
		return err
	}
	for _, m := range ms[:version] {
		if err := apply(ctx, conn.Conn(), m); err != nil {
			return err
		}
	}
	return nil
}
