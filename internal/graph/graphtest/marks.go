package graphtest

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/sperano/gordon/internal/store"
)

// ProjectMarks implements graph.Store: TaskProjects and configured, with
// Marks, in store.ProjectMarks's order.
func (s *Store) ProjectMarks(_ context.Context, configured []string) ([]store.ProjectMark, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("ProjectMarks"); err != nil {
		return nil, err
	}
	var out []store.ProjectMark
	for _, p := range append(s.viewProjects(), configured...) {
		if !slices.ContainsFunc(out, func(m store.ProjectMark) bool { return m.Project == p }) {
			m := s.Marks[p]
			m.Project = p
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b store.ProjectMark) int {
		return cmp.Or(compareBool(a.Archived, b.Archived), compareBool(!a.Favorite || a.Archived, !b.Favorite || b.Archived),
			cmp.Compare(a.Project, b.Project))
	})
	return out, nil
}

// viewProjects are the Views' projects, in the Views' order (repeated).
func (s *Store) viewProjects() []string {
	out := make([]string, 0, len(s.Views))
	for _, v := range s.Views {
		out = append(out, v.Row.Project)
	}
	return out
}

// MarkProject implements graph.Store: store.ErrNoProject for a project
// neither among configured nor in a view.
func (s *Store) MarkProject(_ context.Context, project string, kind store.MarkKind, on bool, by string,
	configured []string) (store.ProjectMark, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("MarkProject"); err != nil {
		return store.ProjectMark{}, err
	}
	if !slices.Contains(configured, project) && !slices.Contains(s.viewProjects(), project) {
		return store.ProjectMark{}, store.ErrNoProject
	}
	if s.Marks == nil {
		s.Marks = map[string]store.ProjectMark{}
	}
	m := s.Marks[project]
	m.Project = project
	switch kind {
	case store.MarkFavorite:
		m.Favorite = on
	case store.MarkArchived:
		m.Archived = on
	default:
		return store.ProjectMark{}, fmt.Errorf("unknown project mark %q", kind)
	}
	s.Marks[project] = m
	s.Markers = append(s.Markers, by)
	return m, nil
}

// compareBool orders false before true.
func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}
