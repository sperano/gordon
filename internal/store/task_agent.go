package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// SetTaskAgent sets the agent of the Vikunja task vikunjaID's row (the
// owner's set-agent command, once its Vikunja assignee is the agent); an
// agent already so is left as it is. ErrNoTaskRow when the task has no
// row.
func (s *Store) SetTaskAgent(ctx context.Context, vikunjaID int64, agent string) error {
	var exists bool
	err := s.pool.QueryRow(ctx, `WITH set AS (
			UPDATE tasks SET agent = $2, updated_at = now()
			WHERE vikunja_id = $1 AND agent IS DISTINCT FROM $2
		)
		SELECT EXISTS (SELECT 1 FROM tasks WHERE vikunja_id = $1)`, vikunjaID, agent).Scan(&exists)
	switch {
	case err != nil:
		return err
	case !exists:
		return ErrNoTaskRow
	}
	return nil
}

// TaskAgent reads the agent of the Vikunja task vikunjaID's row ("" for
// none); ErrNoTaskRow when it has no row.
func (s *Store) TaskAgent(ctx context.Context, vikunjaID int64) (string, error) {
	var agent string
	err := s.pool.QueryRow(ctx, `SELECT coalesce(agent, '') FROM tasks WHERE vikunja_id = $1`,
		vikunjaID).Scan(&agent)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNoTaskRow
	}
	return agent, err
}
