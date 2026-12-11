package graphtest

import (
	"cmp"
	"context"
	"slices"

	"github.com/sperano/gordon/internal/store"
)

// Notifications implements graph.Store as store.Store.Notifications
// does: the newest (highest id) first, at most limit, and every unread
// one counted.
func (s *Store) Notifications(_ context.Context, limit int) ([]store.Notification, int, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("Notifications"); err != nil {
		return nil, 0, err
	}
	out := slices.SortedFunc(slices.Values(s.Notes), func(a, b store.Notification) int {
		return cmp.Compare(b.ID, a.ID)
	})
	unread := 0
	for _, n := range out {
		if n.ReadAt == nil {
			unread++
		}
	}
	return out[:min(limit, len(out))], unread, nil
}

// MarkNotificationsRead implements graph.Store as
// store.Store.MarkNotificationsRead does, writing Now as the read time.
func (s *Store) MarkNotificationsRead(_ context.Context, upTo int64, task *int64) (int64, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("MarkNotificationsRead"); err != nil {
		return 0, err
	}
	var marked int64
	for i, n := range s.Notes {
		if n.ReadAt != nil || n.ID > upTo || (task != nil && n.Task != *task) {
			continue
		}
		at := s.Now
		s.Notes[i].ReadAt = &at
		marked++
	}
	return marked, nil
}
