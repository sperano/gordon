package graph

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/store"
)

// ProjectMarkStore is what the project marks read and write: the web
// role's rights on project_marks.
type ProjectMarkStore interface {
	// ProjectMarks are the projects that have tasks with their marks, in
	// the order projectList answers.
	ProjectMarks(ctx context.Context) ([]store.ProjectMark, error)
	// MarkProject sets one mark of a project that has tasks;
	// store.ErrNoProject for one no task has.
	MarkProject(ctx context.Context, project string, kind store.MarkKind, on bool, by string) (store.ProjectMark, error)
}

// projectList is every project that has tasks, with its marks.
func (r *Resolver) projectList(ctx context.Context) ([]ProjectEntry, error) {
	marks, err := r.Store.ProjectMarks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ProjectEntry, len(marks))
	for i, m := range marks {
		out[i] = projectEntry(m)
	}
	return out, nil
}

// markProject sets the mark kind of project to on as the owner:
// ErrBadProject for an empty project, ErrUnknownProject for one no task
// has.
func (r *Resolver) markProject(ctx context.Context, project string, kind store.MarkKind, on bool) (*ProjectEntry, error) {
	if project == "" {
		return nil, ErrBadProject
	}
	m, err := r.Store.MarkProject(ctx, project, kind, on, r.Owner)
	if errors.Is(err, store.ErrNoProject) {
		return nil, ErrUnknownProject
	}
	if err != nil {
		return nil, err
	}
	out := projectEntry(m)
	return &out, nil
}

func projectEntry(m store.ProjectMark) ProjectEntry {
	return ProjectEntry{Name: m.Project, Favorite: m.Favorite, Archived: m.Archived, Color: m.Color}
}
