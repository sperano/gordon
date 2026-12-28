package graphtest

import (
	"context"
	"maps"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// globalSettings is the global settings' row, the seeded one for nil.
func (s *Store) globalSettings() store.GlobalSettings {
	if s.GlobalSettingsRow == nil {
		return store.GlobalSettings{AutoMerge: store.DefaultAutoMerge, Resources: &store.ResourceDefaults{},
			Accounts: route.AccountSettings{}, Agents: &store.AgentDefaults{}}
	}
	g := *s.GlobalSettingsRow
	if g.Resources == nil {
		g.Resources = &store.ResourceDefaults{}
	}
	if g.Agents == nil {
		g.Agents = &store.AgentDefaults{}
	}
	g.Accounts = maps.Clone(g.Accounts)
	if g.Accounts == nil {
		g.Accounts = route.AccountSettings{}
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
	if g.Accounts == nil {
		// Nor without them the stored accounts' settings.
		g.Accounts = s.globalSettings().Accounts
	}
	if g.Agents == nil {
		// Nor without them the stored default agents.
		g.Agents = s.globalSettings().Agents
	}
	g.Accounts = maps.Clone(g.Accounts)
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

// ResourceDefaults implements graph.Store as the store reads them: the
// project's settings' defaults (none without a row) and the global ones.
func (s *Store) ResourceDefaults(_ context.Context, project string) (store.ResourceDefaultLevels, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("ResourceDefaults"); err != nil {
		return store.ResourceDefaultLevels{}, err
	}
	d := store.ResourceDefaultLevels{Global: *s.globalSettings().Resources}
	if p, ok := s.Settings[project]; ok && p.Resources != nil {
		d.Project = *p.Resources
	}
	return d, nil
}

// AgentDefaults implements graph.Store as the store reads them: the
// project's settings' agents (none without a row) and the global ones.
func (s *Store) AgentDefaults(_ context.Context, project string) (store.AgentDefaultLevels, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("AgentDefaults"); err != nil {
		return store.AgentDefaultLevels{}, err
	}
	d := store.AgentDefaultLevels{Global: *s.globalSettings().Agents}
	if p, ok := s.Settings[project]; ok {
		d.Project = store.AgentDefaults{Implementation: p.DefaultAgent, SessionAgents: *withResources(p).SessionAgents}
	}
	return d, nil
}
