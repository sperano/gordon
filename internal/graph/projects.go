package graph

import (
	"context"
	"errors"
	"slices"

	"github.com/sperano/gordon/internal/store"
)

// ProjectMarkStore is what the project marks read and write: the web
// role's rights on project_marks.
type ProjectMarkStore interface {
	// ProjectMarks are the projects that have tasks or are among
	// configured, with their marks, in the order projectList answers.
	ProjectMarks(ctx context.Context, configured []string) ([]store.ProjectMark, error)
	// MarkProject sets one mark of a project that has tasks or is among
	// configured; store.ErrNoProject for any other.
	MarkProject(ctx context.Context, project string, kind store.MarkKind, on bool, by string,
		configured []string) (store.ProjectMark, error)
}

// projectList is every project that has tasks or is configured, with
// its marks: a project onboarded with no task yet is listed.
func (r *Resolver) projectList(ctx context.Context) ([]ProjectEntry, error) {
	marks, err := r.Store.ProjectMarks(ctx, r.projectNames())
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
// ErrBadProject for an empty project, ErrUnknownProject for one that is
// neither configured nor has a task.
func (r *Resolver) markProject(ctx context.Context, project string, kind store.MarkKind, on bool) (*ProjectEntry, error) {
	if project == "" {
		return nil, ErrBadProject
	}
	m, err := r.Store.MarkProject(ctx, project, kind, on, r.Owner, r.projectNames())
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

// projects are the names of the projects that have tasks (tasks) and of
// the configured ones, each once, sorted.
func (r *Resolver) projects(tasks []string) []string {
	out := slices.Concat(tasks, r.projectNames())
	slices.Sort(out)
	return slices.Compact(out)
}
