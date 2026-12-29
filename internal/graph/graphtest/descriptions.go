package graphtest

import (
	"context"

	"github.com/sperano/gordon/internal/store"
)

// EditTaskDescription implements graph.Store as the store does: the
// view's description becomes text in Markdown unless it already is,
// store.ErrNoTask for a task no view has, store.ErrTaskArchived for an
// archived one, store.ErrDescriptionLocked for one out of the backlog or
// with a plan or planning in Plans. Editors records who made each change,
// in order.
func (s *Store) EditTaskDescription(_ context.Context, id int64, text, by string) (bool, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("EditTaskDescription"); err != nil {
		return false, err
	}
	for i, v := range s.Views {
		if v.ID != id {
			continue
		}
		switch {
		case v.Archived:
			return false, store.ErrTaskArchived
		case v.Row.Status != store.StatusBacklog || len(s.Plans[id].Revisions) > 0 || s.Plans[id].Planning != nil:
			return false, store.ErrDescriptionLocked
		case v.Description != nil && *v.Description == text && v.DescriptionFormat == store.FormatMarkdown:
			return false, nil
		}
		s.Views[i].Description, s.Views[i].DescriptionFormat = &text, store.FormatMarkdown
		s.Editors = append(s.Editors, by)
		return true, nil
	}
	return false, store.ErrNoTask
}

// EditTaskTitle implements graph.Store as the store does: the view's
// title becomes title unless it already is, store.ErrNoTask for a task
// no view has, store.ErrTaskArchived for an archived one. Editors
// records who made each change, in order.
func (s *Store) EditTaskTitle(_ context.Context, id int64, title, by string) (bool, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("EditTaskTitle"); err != nil {
		return false, err
	}
	for i, v := range s.Views {
		if v.ID != id {
			continue
		}
		switch {
		case v.Archived:
			return false, store.ErrTaskArchived
		case v.Row.Title == title:
			return false, nil
		}
		s.Views[i].Row.Title = title
		s.Editors = append(s.Editors, by)
		return true, nil
	}
	return false, store.ErrNoTask
}
