package graphtest

import (
	"context"

	"github.com/sperano/gordon/internal/store"
)

// GlobalChatTask implements graph.Store: the view of origin global-chat,
// store.ErrNoGlobalChat without one.
func (s *Store) GlobalChatTask(context.Context) (int64, int64, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("GlobalChatTask"); err != nil {
		return 0, 0, err
	}
	for _, v := range s.Views {
		if v.Row.Origin == store.OriginGlobalChat {
			v = keyed(v)
			return v.ID, v.Row.Key, nil
		}
	}
	return 0, 0, store.ErrNoGlobalChat
}
