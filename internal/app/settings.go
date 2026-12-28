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

// opsLabelMover moves the tasks of the retired label modes to the ops
// mode (store.Store).
type opsLabelMover interface {
	MoveLabelledOpsTasks(ctx context.Context, modes []store.LegacyOpsLabel) (int, error)
}

// moveLabelledOpsTasks moves the tasks the retired label modes
// (policy ops_label, aws_apply_label, ansible_apply_label and their
// owners) routed to the ops mode with their target, before the worker
// routes anything: routing reads only a task's mode and target now.
func moveLabelledOpsTasks(ctx context.Context, cfg config.Worker, s opsLabelMover, log *slog.Logger) error {
	var modes []store.LegacyOpsLabel
	for _, om := range cfg.Routing.OpsModes() {
		modes = append(modes, store.LegacyOpsLabel{Label: om.LegacyLabel, Owner: om.LegacyOwner,
			Target: string(om.Target), Projects: om.Projects})
	}
	n, err := s.MoveLabelledOpsTasks(ctx, modes)
	if err != nil {
		return err
	}
	if n > 0 {
		log.Info("labelled tasks moved to the ops mode", "tasks", n)
	}
	return nil
}

// discussRetirer turns the rows still in the removed discuss mode into do
// (store.Store).
type discussRetirer interface {
	RetireDiscussRows(ctx context.Context) (int, error)
}

// retireDiscussRows turns the tasks, agent subtasks and project defaults
// still in the removed discuss mode into do, before the worker routes
// anything: the mode checks still admit the value for the pods of the
// previous release, and routing knows ask, do and ops only.
func retireDiscussRows(ctx context.Context, s discussRetirer, log *slog.Logger) error {
	n, err := s.RetireDiscussRows(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		log.Info("discuss rows retired to the do mode", "rows", n)
	}
	return nil
}
