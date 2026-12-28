package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/route"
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
	// Accounts are the subscription accounts' settings (the accounts
	// column), by name: always set by a read, empty when every account
	// is on; a write leaves the stored ones as they are when nil.
	Accounts route.AccountSettings
	// UpdatedAt is set by the store; writes ignore it.
	UpdatedAt time.Time
	// UpdatedBy is who made the last edit, empty for a row never edited;
	// UpdateGlobalSettings requires it.
	UpdatedBy string
}

const globalSettingsColumns = `auto_merge, coalesce(default_cores, ''), coalesce(default_memory, ''), accounts,
	updated_at, coalesce(updated_by, '')`

func scanGlobalSettings(row pgx.Row) (GlobalSettings, error) {
	g := GlobalSettings{Resources: &ResourceDefaults{}}
	var accounts []byte
	err := row.Scan(&g.AutoMerge, &g.Resources.Cores, &g.Resources.Memory, &accounts, &g.UpdatedAt, &g.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return GlobalSettings{}, ErrNoGlobalSettings
	}
	if err != nil {
		return GlobalSettings{}, err
	}
	g.Accounts, err = decodeAccountSettings(accounts)
	return g, err
}

// decodeAccountSettings is a stored accounts column; never nil.
func decodeAccountSettings(raw []byte) (route.AccountSettings, error) {
	out := route.AccountSettings{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("global_settings.accounts: %w", err)
	}
	return out, nil
}

// encodeAccountSettings is a's accounts column; nil (SQL NULL, the
// stored column kept) for nil.
func encodeAccountSettings(a route.AccountSettings) ([]byte, error) {
	if a == nil {
		return nil, nil
	}
	return json.Marshal(a)
}

// GlobalSettings reads the global settings' row.
func (s *Store) GlobalSettings(ctx context.Context) (GlobalSettings, error) {
	return scanGlobalSettings(s.pool.QueryRow(ctx, `SELECT `+globalSettingsColumns+` FROM global_settings`))
}

// UpdateGlobalSettings replaces the global settings with g and returns
// the stored row, recording g.UpdatedBy as its editor; ErrNoEditor
// without one. A nil g.Resources keeps the stored cores and memory
// defaults, and a nil g.Accounts the stored accounts' settings.
func (s *Store) UpdateGlobalSettings(ctx context.Context, g GlobalSettings) (GlobalSettings, error) {
	if g.UpdatedBy == "" {
		return GlobalSettings{}, ErrNoEditor
	}
	accounts, err := encodeAccountSettings(g.Accounts)
	if err != nil {
		return GlobalSettings{}, err
	}
	if g.Resources == nil {
		return scanGlobalSettings(s.pool.QueryRow(ctx, `UPDATE global_settings
			SET auto_merge = $1, accounts = coalesce($3::jsonb, accounts), updated_at = now(), updated_by = $2
			RETURNING `+globalSettingsColumns,
			g.AutoMerge, g.UpdatedBy, accounts))
	}
	return scanGlobalSettings(s.pool.QueryRow(ctx, `UPDATE global_settings
		SET auto_merge = $1, default_cores = nullif($3, ''), default_memory = nullif($4, ''),
			accounts = coalesce($5::jsonb, accounts), updated_at = now(), updated_by = $2
		RETURNING `+globalSettingsColumns,
		g.AutoMerge, g.UpdatedBy, g.Resources.Cores, g.Resources.Memory, accounts))
}

// AccountSettings reads the subscription accounts' settings (the global
// settings' accounts); empty when every account is on.
func (s *Store) AccountSettings(ctx context.Context) (route.AccountSettings, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT accounts FROM global_settings`).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoGlobalSettings
	}
	if err != nil {
		return nil, err
	}
	return decodeAccountSettings(raw)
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
