package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/sperano/gordon/internal/apiv2"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/settings"
	"github.com/sperano/gordon/internal/store"
)

// v2API is the receiver's /v2/ tree: the project settings, task
// transcript, task status and command routes are on, for the owner alone,
// when the configuration names the owner (it read the routing file).
func v2API(cfg config.Receiver, s *store.Store) *apiv2.API {
	api := apiv2.New(s, apiv2.BuildVersion())
	if cfg.V2Owner != "" {
		api.WithOwner(cfg.V2Owner)
		api.WithSettings(apiv2.SettingsConfig{Store: s, Routing: cfg.Routing})
		api.WithTranscript(apiv2.TranscriptConfig{Store: s})
		api.WithTasks(apiv2.TasksConfig{Store: s})
	}
	return api
}

// projectSeeder reads the global settings (store.GlobalSettings) and
// inserts project settings rows (store.SeedProjectSettings).
type projectSeeder interface {
	GlobalSettings(ctx context.Context) (store.GlobalSettings, error)
	SeedProjectSettings(ctx context.Context, seeds []store.ProjectSettings) (int, error)
}

// seedProjectSettings gives each configured project without settings its
// seeded ones (internal/settings), its agent the global implementation
// agent when one is set, before the task sync can create a task that
// inherits them.
func seedProjectSettings(ctx context.Context, cfg config.Worker, s projectSeeder, log *slog.Logger) error {
	var limits dispatch.Limits
	if cfg.Kelos != nil {
		limits = cfg.Kelos.Dispatch.Limits
	}
	g, err := s.GlobalSettings(ctx)
	if err != nil && !errors.Is(err, store.ErrNoGlobalSettings) {
		return fmt.Errorf("reading the global settings: %w", err)
	}
	var global string
	if g.Agents != nil {
		global = g.Agents.Implementation
	}
	n, err := s.SeedProjectSettings(ctx, settings.Seeds(cfg.Routing, limits, global))
	if err != nil {
		return fmt.Errorf("seeding project settings: %w", err)
	}
	if n > 0 {
		log.Info("project settings seeded", "projects", n)
	}
	return nil
}
