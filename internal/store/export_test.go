package store

import (
	"context"

	"github.com/sperano/gordon/internal/event"
)

// MigrationLockKey exposes the advisory lock key to the external tests.
const MigrationLockKey = migrationLockKey

// GordonTables exposes the tables a role's grants are revoked on.
var GordonTables = gordonTables

// TaskPassLockKey exposes the task sync pass lock key to the external tests.
const TaskPassLockKey = taskPassLockKey

// MigrateTo applies the v1 migrations up to version, for the tests of a
// later migration's effect on rows of an earlier schema.
func (s *Store) MigrateTo(ctx context.Context, version int) error {
	return s.migrateTrackTo(ctx, trackV1, version)
}

// MigrateV2To applies every v1 migration, then the v2 migrations up to
// version: a database an earlier release migrated.
func (s *Store) MigrateV2To(ctx context.Context, version int) error {
	if err := s.migrateTrackTo(ctx, trackV1, len(trackV1.embedded())); err != nil {
		return err
	}
	return s.migrateTrackTo(ctx, trackV2, version)
}

// migrateTrackTo applies tr's migrations up to version.
func (s *Store) migrateTrackTo(ctx context.Context, tr track, version int) error {
	ms := tr.embedded()
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, createVersions(tr)); err != nil {
		return err
	}
	for _, m := range ms[:version] {
		if err := apply(ctx, conn.Conn(), tr, m); err != nil {
			return err
		}
	}
	return nil
}

// MigrationNamesV2 are the file names of the v2 migrations, in order.
func MigrationNamesV2() []string {
	var out []string
	for _, m := range trackV2.embedded() {
		out = append(out, m.name)
	}
	return out
}

// AcceptAgentCommandWithin is AcceptAgentCommand with limit in place of
// MaxAgentCommandsPerTask.
func (s *Store) AcceptAgentCommandWithin(ctx context.Context, c event.Command, limit int) (string, bool, error) {
	return s.acceptAgentCommand(ctx, c, limit, MaxWorkstationCommands)
}

// AcceptWorkstationCommandWithin is AcceptAgentCommand with
// workstationLimit in place of MaxWorkstationCommands.
func (s *Store) AcceptWorkstationCommandWithin(ctx context.Context, c event.Command,
	workstationLimit int) (string, bool, error) {
	return s.acceptAgentCommand(ctx, c, MaxAgentCommandsPerTask, workstationLimit)
}

// AgentCommandLockPrefix exposes the agent command lock key's prefix to
// the external tests.
const AgentCommandLockPrefix = agentCommandLockPrefix

// APITokenNameLockPrefix exposes the mint's per-owner lock key prefix to
// the external tests.
const APITokenNameLockPrefix = apiTokenNameLockPrefix
