package app

import (
	"context"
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
		api.WithChat(apiv2.ChatConfig{Store: s, Enabled: cfg.Routing.GlobalSession != nil})
	}
	return api
}

// projectSeeder inserts project settings rows (store.SeedProjectSettings).
type projectSeeder interface {
	SeedProjectSettings(ctx context.Context, seeds []store.ProjectSettings) (int, error)
}

// seedProjectSettings gives each configured project without settings its
// seeded ones (internal/settings), before the task sync can create a task
// that inherits them.
func seedProjectSettings(ctx context.Context, cfg config.Worker, s projectSeeder, log *slog.Logger) error {
	var limits dispatch.Limits
	if cfg.Kelos != nil {
		limits = cfg.Kelos.Dispatch.Limits
	}
	n, err := s.SeedProjectSettings(ctx, settings.Seeds(cfg.Routing, limits))
	if err != nil {
		return fmt.Errorf("seeding project settings: %w", err)
	}
	if n > 0 {
		log.Info("project settings seeded", "projects", n)
	}
	return nil
}
