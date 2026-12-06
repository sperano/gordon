package store

import (
	"context"

	"github.com/sperano/gordon/internal/event"
)

// MigrationLockKey exposes the advisory lock key to the external tests.
const MigrationLockKey = migrationLockKey

// TaskPassLockKey exposes the task sync pass lock key to the external tests.
const TaskPassLockKey = taskPassLockKey

// MigrateTo applies the v1 migrations up to version, for the tests of a
// later migration's effect on rows of an earlier schema.
func (s *Store) MigrateTo(ctx context.Context, version int) error {
	ms := trackV1.embedded()
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, createVersions(trackV1)); err != nil {
		return err
	}
	for _, m := range ms[:version] {
		if err := apply(ctx, conn.Conn(), trackV1, m); err != nil {
			return err
		}
	}
	return nil
}

// AcceptAgentCommandWithin is AcceptAgentCommand with limit in place of
// MaxAgentCommandsPerTask.
func (s *Store) AcceptAgentCommandWithin(ctx context.Context, c event.Command, limit int) (string, bool, error) {
	return s.acceptAgentCommand(ctx, c, limit)
}

// AgentCommandLockPrefix exposes the agent command lock key's prefix to
// the external tests.
const AgentCommandLockPrefix = agentCommandLockPrefix
