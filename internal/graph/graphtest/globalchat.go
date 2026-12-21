package graphtest

import (
	"context"

	"github.com/sperano/gordon/internal/store"
)

// GlobalChatTask implements graph.Store: the view of origin global-chat,
// store.ErrNoGlobalChat without one.
func (s *Store) GlobalChatTask(context.Context) (int64, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("GlobalChatTask"); err != nil {
		return 0, err
	}
	for _, v := range s.Views {
		if v.Row.Origin == store.OriginGlobalChat {
			return v.ID, nil
		}
	}
	return 0, store.ErrNoGlobalChat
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

// ProjectChatTask implements graph.Store as the store does: the view of
// origin project-chat in project, created on its first read with the
// Gordon id after the highest of Views.
func (s *Store) ProjectChatTask(_ context.Context, project string) (int64, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("ProjectChatTask"); err != nil {
		return 0, err
	}
	for _, v := range s.Views {
		if v.Row.Origin == store.OriginProjectChat && v.Row.Project == project {
			return v.ID, nil
		}
	}
	var last int64
	for _, v := range s.Views {
		last = max(last, v.ID)
	}
	v := store.TaskView{ID: last + 1}
	v.Row.Project, v.Row.Title, v.Row.Origin = project, project+" chat", store.OriginProjectChat
	v.Row.Status, v.Row.Mode = store.StatusBacklog, store.ModeAsk
	s.Views = append(s.Views, v)
	return v.ID, nil
}
