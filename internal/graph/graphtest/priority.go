package graphtest

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/store"
)

// SetTaskPriority implements graph.Store as store.Store.SetTaskPriority
// does: store.ErrBadPriority for a priority none of store.Priorities,
// store.ErrNoTask for a task no view has, store.ErrTaskArchived for an
// archived one.
func (s *Store) SetTaskPriority(_ context.Context, id int64, p store.TaskPriority) (bool, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("SetTaskPriority"); err != nil {
		return false, err
	}
	if p != store.PriorityNone && !slices.Contains(store.Priorities, p) {
		return false, store.ErrBadPriority
	}
	for i, v := range s.Views {
		switch {
		case v.ID != id:
			continue
		case v.Archived:
			return false, store.ErrTaskArchived
		case v.Priority == p:
			return false, nil
		}
		s.Views[i].Priority = p
		return true, nil
	}
	return false, store.ErrNoTask
}
