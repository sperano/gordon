package graphtest

import (
	"context"

	"github.com/sperano/gordon/internal/store"
)

// globalSettings is the global settings' row, the seeded one for nil.
func (s *Store) globalSettings() store.GlobalSettings {
	if s.GlobalSettingsRow == nil {
		return store.GlobalSettings{AutoMerge: store.DefaultAutoMerge}
	}
	return *s.GlobalSettingsRow
}

// GlobalSettings implements graph.Store.
func (s *Store) GlobalSettings(_ context.Context) (store.GlobalSettings, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("GlobalSettings"); err != nil {
		return store.GlobalSettings{}, err
	}
	return s.globalSettings(), nil
}

// UpdateGlobalSettings implements graph.Store: the row replaced, its
// UpdatedAt set to SettingsNow.
func (s *Store) UpdateGlobalSettings(_ context.Context, g store.GlobalSettings) (store.GlobalSettings, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("UpdateGlobalSettings"); err != nil {
		return store.GlobalSettings{}, err
	}
	if g.UpdatedBy == "" {
		return store.GlobalSettings{}, store.ErrNoEditor
	}
	g.UpdatedAt = s.SettingsNow
	s.GlobalSettingsRow = &g
	return g, nil
}

// AutoMergeDefault implements graph.Store as the store resolves it: the
// project's setting, else the global one.
func (s *Store) AutoMergeDefault(_ context.Context, project string) (bool, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("AutoMergeDefault"); err != nil {
		return false, err
	}
	global := s.globalSettings().AutoMerge
	if p, ok := s.Settings[project]; ok && p.AutoMerge != nil {
		return *p.AutoMerge, nil
	}
	return global, nil
}
