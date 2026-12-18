package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ProjectMark is a listed project (one that has tasks, or a configured
// one), with the owner's marks on it (project_marks; neither without a
// row).
type ProjectMark struct {
	Project  string
	Favorite bool
	Archived bool
	Color    string
}

// MarkKind names one of a project's marks.
type MarkKind string

// The marks a project takes.
const (
	MarkFavorite MarkKind = "favorite"
	MarkArchived MarkKind = "archived"
)

// ErrNoProject refuses a mark on a project that is neither configured
// nor has a task (the global chat task's reserved project included).
var ErrNoProject = errors.New("no task or configuration has this project")

// ErrNoMarker refuses a mark without who set it.
var ErrNoMarker = errors.New("a project mark needs who set it")

// markUpserts set one mark of a project ($1) to $2 as $3, creating its
// row on its first mark, and return its row; no row when the project is
// neither among the configured ones ($4) nor has a task. One statement
// per kind, so the column is never built from input.
var markUpserts = map[MarkKind]string{
	MarkFavorite: markUpsert("favorite"),
	MarkArchived: markUpsert("archived"),
}

func markUpsert(column string) string {
	return `INSERT INTO project_marks (project, ` + column + `, updated_by)
		SELECT $1, $2, $3 WHERE $1 = ANY($4::text[])
			OR EXISTS (SELECT 1 FROM tasks t WHERE project = $1 AND ` + notGlobalChat + `)
		ON CONFLICT (project) DO UPDATE SET ` + column + ` = EXCLUDED.` + column + `,
			updated_at = now(), updated_by = EXCLUDED.updated_by
	RETURNING project, favorite, archived,
		coalesce((SELECT color FROM project_settings WHERE project = $1), '')`
}

// ProjectMarks reads every project that has tasks (the global chat
// task's reserved project is none) or is among configured, so that a
// project onboarded with no task yet is listed, with its marks: the
// favorites first, then the others, the archived ones last (whether
// favorite or not), each part by name.
func (s *Store) ProjectMarks(ctx context.Context, configured []string) ([]ProjectMark, error) {
	rows, err := s.pool.Query(ctx, `SELECT project, favorite, archived, color FROM (
			SELECT p.project, coalesce(m.favorite, false) AS favorite, coalesce(m.archived, false) AS archived,
				coalesce(s.color, '') AS color
			FROM (SELECT project FROM tasks t WHERE `+notGlobalChat+`
				UNION SELECT unnest($1::text[])) p LEFT JOIN project_marks m ON m.project = p.project
			LEFT JOIN project_settings s ON s.project = p.project
		) p ORDER BY archived, NOT (favorite AND NOT archived), project`, configured)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ProjectMark, error) { return scanProjectMark(r) })
}

// MarkProject sets the mark kind of project to on, recording by as who
// set it, and returns the project's marks: ErrNoProject when the project
// is neither among configured nor has a task, ErrNoMarker without by.
// Setting a mark to what it is changes nothing but its updated_at and
// who set it last.
func (s *Store) MarkProject(ctx context.Context, project string, kind MarkKind, on bool, by string,
	configured []string) (ProjectMark, error) {
	q, ok := markUpserts[kind]
	if !ok {
		return ProjectMark{}, fmt.Errorf("unknown project mark %q", kind)
	}
	if by == "" {
		return ProjectMark{}, ErrNoMarker
	}
	m, err := scanProjectMark(s.pool.QueryRow(ctx, q, project, on, by, configured))
	if errors.Is(err, pgx.ErrNoRows) {
		return ProjectMark{}, ErrNoProject
	}
	return m, err
}

func scanProjectMark(row pgx.Row) (ProjectMark, error) {
	var m ProjectMark
	err := row.Scan(&m.Project, &m.Favorite, &m.Archived, &m.Color)
	return m, err
}
