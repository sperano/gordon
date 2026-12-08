package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ProjectSnapshot is what the Vikunja import keeps of a Vikunja project
// (vikunja_project_imports): its object as listed, and its views with
// each Kanban view's buckets.
type ProjectSnapshot struct {
	Snapshot json.RawMessage
	Views    json.RawMessage
}

// ProjectImportOf reads what the import kept of Vikunja project id, and
// false when it kept nothing.
func (s *Store) ProjectImportOf(ctx context.Context, id int64) (ProjectSnapshot, bool, error) {
	var p ProjectSnapshot
	err := s.pool.QueryRow(ctx, `SELECT snapshot, views FROM vikunja_project_imports
		WHERE vikunja_project_id = $1`, id).Scan(&p.Snapshot, &p.Views)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, false, nil
	}
	return p, err == nil, err
}

// ImportProject keeps p for Vikunja project id, replacing what an
// earlier import kept.
func (s *Store) ImportProject(ctx context.Context, id int64, p ProjectSnapshot) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO vikunja_project_imports (vikunja_project_id, snapshot, views)
		VALUES ($1, $2, $3)
		ON CONFLICT (vikunja_project_id) DO UPDATE SET snapshot = $2, views = $3, imported_at = now()`,
		id, p.Snapshot, p.Views)
	return err
}
