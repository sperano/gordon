package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// DefaultAutoMerge is a new task's auto-merge default when neither its
// project nor the global settings say: a database whose global_settings
// row is missing (migration 202612240425_auto_merge_settings adds it, on).
const DefaultAutoMerge = true

// ErrNoGlobalSettings is a database whose migrations did not add the
// global settings' row.
var ErrNoGlobalSettings = errors.New("no global settings row")

// GlobalSettings are the owner's settings that are no project's (the
// global_settings row): AutoMerge is the auto-merge default of every
// project whose own (ProjectSettings.AutoMerge) is unset, Resources the
// cores and memory defaults of every project whose own are unset.
type GlobalSettings struct {
	AutoMerge bool
	// Resources are always set by a read; a write leaves the stored ones
	// as they are when nil (the /v2/ route, which does not know the
	// configured choices).
	Resources *ResourceDefaults
	// UpdatedAt is set by the store; writes ignore it.
	UpdatedAt time.Time
	// UpdatedBy is who made the last edit, empty for a row never edited;
	// UpdateGlobalSettings requires it.
	UpdatedBy string
}

const globalSettingsColumns = `auto_merge, coalesce(default_cores, ''), coalesce(default_memory, ''), updated_at,
	coalesce(updated_by, '')`

func scanGlobalSettings(row pgx.Row) (GlobalSettings, error) {
	g := GlobalSettings{Resources: &ResourceDefaults{}}
	err := row.Scan(&g.AutoMerge, &g.Resources.Cores, &g.Resources.Memory, &g.UpdatedAt, &g.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return GlobalSettings{}, ErrNoGlobalSettings
	}
	return g, err
}

// GlobalSettings reads the global settings' row.
func (s *Store) GlobalSettings(ctx context.Context) (GlobalSettings, error) {
	return scanGlobalSettings(s.pool.QueryRow(ctx, `SELECT `+globalSettingsColumns+` FROM global_settings`))
}

// UpdateGlobalSettings replaces the global settings with g and returns
// the stored row, recording g.UpdatedBy as its editor; ErrNoEditor
// without one. A nil g.Resources keeps the stored cores and memory
// defaults.
func (s *Store) UpdateGlobalSettings(ctx context.Context, g GlobalSettings) (GlobalSettings, error) {
	if g.UpdatedBy == "" {
		return GlobalSettings{}, ErrNoEditor
	}
	if g.Resources == nil {
		return scanGlobalSettings(s.pool.QueryRow(ctx, `UPDATE global_settings
			SET auto_merge = $1, updated_at = now(), updated_by = $2 RETURNING `+globalSettingsColumns,
			g.AutoMerge, g.UpdatedBy))
	}
	return scanGlobalSettings(s.pool.QueryRow(ctx, `UPDATE global_settings
		SET auto_merge = $1, default_cores = nullif($3, ''), default_memory = nullif($4, ''), updated_at = now(),
			updated_by = $2 RETURNING `+globalSettingsColumns,
		g.AutoMerge, g.UpdatedBy, g.Resources.Cores, g.Resources.Memory))
}

// AutoMergeDefault is whether a new task of project takes the trusted
// auto-merge label when its creation does not say: the project's own
// setting, else the global one, else DefaultAutoMerge.
func (s *Store) AutoMergeDefault(ctx context.Context, project string) (bool, error) {
	var on bool
	err := s.pool.QueryRow(ctx, `SELECT coalesce((SELECT auto_merge FROM project_settings WHERE project = $1),
		(SELECT auto_merge FROM global_settings), $2)`, project, DefaultAutoMerge).Scan(&on)
	return on, err
}
