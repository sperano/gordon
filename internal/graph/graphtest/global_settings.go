package graphtest

import (
	"cmp"
	"context"

	"github.com/sperano/gordon/internal/store"
)

// globalSettings is the global settings' row, the seeded one for nil.
func (s *Store) globalSettings() store.GlobalSettings {
	if s.GlobalSettingsRow == nil {
		return store.GlobalSettings{AutoMerge: store.DefaultAutoMerge, Resources: &store.ResourceDefaults{}}
	}
	g := *s.GlobalSettingsRow
	if g.Resources == nil {
		g.Resources = &store.ResourceDefaults{}
	}
	return g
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
	if g.Resources == nil {
		// A write without them keeps the stored cores and memory defaults.
		g.Resources = s.globalSettings().Resources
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

// ResourceDefaults implements graph.Store as the store resolves them:
// each of the project's settings' defaults, else the global one.
func (s *Store) ResourceDefaults(_ context.Context, project string) (store.ResourceDefaults, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("ResourceDefaults"); err != nil {
		return store.ResourceDefaults{}, err
	}
	d := *s.globalSettings().Resources
	if p, ok := s.Settings[project]; ok && p.Resources != nil {
		d.Cores = cmp.Or(p.Resources.Cores, d.Cores)
		d.Memory = cmp.Or(p.Resources.Memory, d.Memory)
	}
	return d, nil
}
