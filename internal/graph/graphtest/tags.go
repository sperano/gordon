package graphtest

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/store"
)

// The owner's tags as store.Store keeps them: TagColors are the tags'
// colours, by name; a view's Tags are the task's.

// Tags implements graph.Store as store.Store.Tags does: the first
// store.MaxListedTags tags, by name, with how many views not deleted
// carry each.
func (s *Store) Tags(_ context.Context) ([]store.Tag, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("Tags"); err != nil {
		return nil, err
	}
	var out []store.Tag
	names := slices.Sorted(maps.Keys(s.TagColors))
	for _, name := range names[:min(len(names), store.MaxListedTags)] {
		out = append(out, store.Tag{Name: name, Color: s.TagColors[name], Tasks: s.tagged(name)})
	}
	return out, nil
}

// tagged counts the views not deleted that carry tag name.
func (s *Store) tagged(name string) int {
	n := 0
	for _, v := range s.Views {
		if !v.Deleted && slices.ContainsFunc(v.Tags, func(g store.TaskTag) bool { return g.Name == name }) {
			n++
		}
	}
	return n
}

// SetTaskTags implements graph.Store as store.Store.SetTaskTags does:
// the names normalized (store.NormalizeTags), each new tag in the next
// preset colour by name, a change setting the view's UpdatedAt to Now;
// store.ErrNoTask for a task no view has,
// store.ErrTaskArchived for an archived one.
func (s *Store) SetTaskTags(_ context.Context, id int64, names []string) (bool, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("SetTaskTags"); err != nil {
		return false, err
	}
	tags, err := store.NormalizeTags(names)
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(s.Views, func(v store.TaskView) bool { return v.ID == id })
	switch {
	case i < 0:
		return false, store.ErrNoTask
	case s.Views[i].Archived:
		return false, store.ErrTaskArchived
	}
	if s.TagColors == nil {
		s.TagColors = map[string]string{}
	}
	var out []store.TaskTag
	for _, name := range tags {
		if _, ok := s.TagColors[name]; !ok {
			s.TagColors[name] = store.ColorPresets[len(s.TagColors)%len(store.ColorPresets)]
		}
		out = append(out, store.TaskTag{Name: name, Color: s.TagColors[name]})
	}
	changed := !slices.Equal(s.Views[i].Tags, out)
	s.Views[i].Tags = out
	if changed {
		s.Views[i].UpdatedAt = s.Now
	}
	return changed, nil
}

// UpdateTag implements graph.Store as store.Store.UpdateTag does.
func (s *Store) UpdateTag(_ context.Context, name string, e store.TagEdit) (store.Tag, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("UpdateTag"); err != nil {
		return store.Tag{}, err
	}
	old, err := store.NormalizeTag(name)
	if err != nil {
		return store.Tag{}, store.ErrNoTag
	}
	n, err := store.NormalizeTag(e.Name)
	switch {
	case err != nil:
		return store.Tag{}, err
	case e.Color != nil && !store.ValidTagColor(*e.Color):
		return store.Tag{}, store.ErrBadTagColor
	}
	color, ok := s.TagColors[old]
	if !ok {
		return store.Tag{}, store.ErrNoTag
	}
	if e.Color != nil {
		color = *e.Color
	}
	if _, taken := s.TagColors[n]; taken && n != old {
		return store.Tag{}, store.ErrTagExists
	}
	delete(s.TagColors, old)
	s.TagColors[n] = color
	for i := range s.Views {
		for j, g := range s.Views[i].Tags {
			if g.Name == old {
				s.Views[i].Tags[j] = store.TaskTag{Name: n, Color: color}
			}
		}
		slices.SortFunc(s.Views[i].Tags, func(a, b store.TaskTag) int { return strings.Compare(a.Name, b.Name) })
	}
	return store.Tag{Name: n, Color: color, Tasks: s.tagged(n)}, nil
}

// DeleteTag implements graph.Store as store.Store.DeleteTag does.
func (s *Store) DeleteTag(_ context.Context, name string) (bool, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("DeleteTag"); err != nil {
		return false, err
	}
	n, err := store.NormalizeTag(name)
	if _, ok := s.TagColors[n]; err != nil || !ok {
		return false, nil
	}
	delete(s.TagColors, n)
	for i := range s.Views {
		s.Views[i].Tags = slices.DeleteFunc(s.Views[i].Tags, func(g store.TaskTag) bool { return g.Name == n })
	}
	return true, nil
}
