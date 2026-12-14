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

// GlobalSessionState implements graph.Store: Global.
func (s *Store) GlobalSessionState(context.Context) (store.GlobalSession, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("GlobalSessionState"); err != nil {
		return store.GlobalSession{}, err
	}
	return s.Global, nil
}

// SetGlobalSessionTemplate implements graph.Store as the store does: a
// new choice counts a revision at SettingsNow.
func (s *Store) SetGlobalSessionTemplate(_ context.Context, template, by string) (store.GlobalSession, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("SetGlobalSessionTemplate"); err != nil {
		return store.GlobalSession{}, err
	}
	if s.Global.Template != template {
		s.Global.Template, s.Global.UpdatedBy, s.Global.UpdatedAt = template, by, s.SettingsNow
		s.Global.Revision++
	}
	return s.Global, nil
}
