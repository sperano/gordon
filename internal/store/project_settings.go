package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ProjectSettings are a project's defaults (the project_settings row): a
// new task inherits DefaultAgent and DefaultEffort when its creation gives it
// none, FixSuggestions as its fix-suggestions flag and AutoMerge, unless
// its creation says, as whether it takes the trusted auto-merge label. An
// empty DefaultEffort is NULL, the agent's own default; a ConcurrencySlots
// of 0 is unbounded; a nil AutoMerge (NULL) follows the global setting
// (GlobalSettings.AutoMerge), each empty one of Resources the global
// setting's (GlobalSettings.Resources), and each empty one of
// SessionAgents the global setting's (GlobalSettings.Agents).
type ProjectSettings struct {
	Project          string
	Color            string
	DefaultAgent     string
	DefaultMode      TaskMode
	DefaultEffort    string
	Reviewers        []string
	ConcurrencySlots int
	FixSuggestions   bool
	AutoMerge        *bool
	// Resources are always set by a read; a write leaves the stored ones
	// as they are when nil (the /v2/ route, which does not know the
	// configured choices), and the seed inserts none.
	Resources *ResourceDefaults
	// SessionAgents are the project's chat and planning agents: always
	// set by a read; a write leaves the stored ones as they are when nil
	// (a client that predates them), and the seed inserts none.
	SessionAgents *SessionAgents
	// UpdatedAt is set by the store; writes ignore it.
	UpdatedAt time.Time
	// UpdatedBy is who made the last edit (the /v2/ caller), empty for a
	// row never edited; UpdateProjectSettings requires it.
	UpdatedBy string
}

// ErrNoProjectSettings reports a project without a settings row.
var ErrNoProjectSettings = errors.New("project has no settings")

// ErrNoEditor refuses an edit that does not say who made it.
var ErrNoEditor = errors.New("settings edit without its editor")

// ErrSettingsChanged refuses an edit of settings somebody edited since
// the editor read them (UpdateProjectSettingsIf).
var ErrSettingsChanged = errors.New("project settings changed since they were read")

// rowQuerier is what an update of a settings row runs on: the pool, or
// the transaction that checked the row first.
type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// projectSettingsColumns are the columns readProjectSettings scans, in
// its order.
const projectSettingsColumns = `project, coalesce(color, ''), default_agent, default_mode, coalesce(default_effort, ''), reviewers,
	concurrency_slots, fix_suggestions, auto_merge, coalesce(default_cores, ''), coalesce(default_memory, ''), updated_at,
	coalesce(updated_by, ''), coalesce(chat_agent, ''), coalesce(plan_agent, '')`

// SeedProjectSettings inserts each project's settings unless the project
// already has a row (an edited row is never overwritten) and returns how
// many it inserted.
func (s *Store) SeedProjectSettings(ctx context.Context, seeds []ProjectSettings) (int, error) {
	var inserted int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, p := range seeds {
			tag, err := tx.Exec(ctx, `INSERT INTO project_settings
					(project, color, default_agent, default_mode, default_effort, reviewers, concurrency_slots,
						fix_suggestions, auto_merge)
				VALUES ($1, nullif($2, ''), $3, $4, nullif($5, ''), $6, $7, $8, $9) ON CONFLICT (project) DO NOTHING`,
				p.Project, p.Color, p.DefaultAgent, string(p.DefaultMode), p.DefaultEffort, nonNil(p.Reviewers),
				p.ConcurrencySlots, p.FixSuggestions, p.AutoMerge)
			if err != nil {
				return fmt.Errorf("seeding project %s: %w", p.Project, err)
			}
			inserted += int(tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return inserted, nil
}

// ProjectSettings reads a project's settings; ErrNoProjectSettings when
// it has none.
func (s *Store) ProjectSettings(ctx context.Context, project string) (ProjectSettings, error) {
	return readProjectSettings(s.pool.QueryRow(ctx,
		"SELECT "+projectSettingsColumns+" FROM project_settings WHERE project = $1", project))
}

// UpdateProjectSettings replaces the settings of p.Project and returns
// the stored row, recording p.UpdatedBy as its editor; ErrNoEditor
// without one, ErrNoProjectSettings when the project has none (only the
// seed creates a row).
func (s *Store) UpdateProjectSettings(ctx context.Context, p ProjectSettings) (ProjectSettings, error) {
	return updateProjectSettings(ctx, s.pool, p, false)
}

// UpdateProjectSettingsPreservingColor is UpdateProjectSettings for a
// client that predates project colors. The color is kept by the UPDATE,
// so a concurrent color edit cannot be overwritten by a stale read.
func (s *Store) UpdateProjectSettingsPreservingColor(ctx context.Context, p ProjectSettings) (ProjectSettings, error) {
	return updateProjectSettings(ctx, s.pool, p, true)
}

// UpdateProjectSettingsIf is UpdateProjectSettings for an editor who read
// the row when its UpdatedAt was unchanged: ErrSettingsChanged when the
// row was edited since (the row is locked between the check and the
// write, so two editors of one reading cannot both win).
func (s *Store) UpdateProjectSettingsIf(ctx context.Context, p ProjectSettings, unchanged time.Time) (ProjectSettings, error) {
	return s.updateProjectSettingsIf(ctx, p, unchanged, false)
}

// UpdateProjectSettingsPreservingColorIf is UpdateProjectSettingsIf for a
// client that predates project colors.
func (s *Store) UpdateProjectSettingsPreservingColorIf(ctx context.Context, p ProjectSettings, unchanged time.Time) (ProjectSettings, error) {
	return s.updateProjectSettingsIf(ctx, p, unchanged, true)
}

func (s *Store) updateProjectSettingsIf(ctx context.Context, p ProjectSettings, unchanged time.Time, preserveColor bool) (ProjectSettings, error) {
	var out ProjectSettings
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var at time.Time
		err := tx.QueryRow(ctx, "SELECT updated_at FROM project_settings WHERE project = $1 FOR UPDATE", p.Project).Scan(&at)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNoProjectSettings
		case err != nil:
			return err
		case !at.Equal(unchanged):
			return ErrSettingsChanged
		}
		out, err = updateProjectSettings(ctx, tx, p, preserveColor)
		return err
	})
	if err != nil {
		return ProjectSettings{}, err
	}
	return out, nil
}

// updateProjectSettings is UpdateProjectSettings on q. Only a write
// with Resources sets the cores and memory defaults, which the
// receiver's role may not update, and only one with SessionAgents the
// chat and planning agents.
func updateProjectSettings(ctx context.Context, q rowQuerier, p ProjectSettings, preserveColor bool) (ProjectSettings, error) {
	if p.UpdatedBy == "" {
		return ProjectSettings{}, ErrNoEditor
	}
	set := optionalSet{args: []any{p.Project, p.Color, p.DefaultAgent, string(p.DefaultMode), p.DefaultEffort,
		nonNil(p.Reviewers), p.ConcurrencySlots, p.FixSuggestions, p.UpdatedBy, preserveColor, p.AutoMerge}}
	if p.Resources != nil {
		set.text("default_cores", p.Resources.Cores)
		set.text("default_memory", p.Resources.Memory)
	}
	if p.SessionAgents != nil {
		set.text("chat_agent", p.SessionAgents.Chat)
		set.text("plan_agent", p.SessionAgents.Plan)
	}
	return readProjectSettings(q.QueryRow(ctx, `UPDATE project_settings
		SET color = CASE WHEN $10 THEN color ELSE nullif($2, '') END, default_agent = $3,
			default_mode = $4, default_effort = nullif($5, ''), reviewers = $6, concurrency_slots = $7,
			fix_suggestions = $8, auto_merge = $11, `+set.clause+`updated_at = now(), updated_by = $9
		WHERE project = $1 RETURNING `+projectSettingsColumns, set.args...))
}

// optionalSet builds the assignments of an UPDATE's optional columns
// after its fixed arguments: each a text column set to its value, NULL
// for "".
type optionalSet struct {
	args   []any
	clause string
}

// text adds column = nullif(value, ”).
func (o *optionalSet) text(column, value string) {
	o.args = append(o.args, value)
	o.clause += fmt.Sprintf("%s = nullif($%d, ''), ", column, len(o.args))
}

func readProjectSettings(row pgx.Row) (ProjectSettings, error) {
	p := ProjectSettings{Resources: &ResourceDefaults{}, SessionAgents: &SessionAgents{}}
	var mode string
	err := row.Scan(&p.Project, &p.Color, &p.DefaultAgent, &mode, &p.DefaultEffort, &p.Reviewers, &p.ConcurrencySlots,
		&p.FixSuggestions, &p.AutoMerge, &p.Resources.Cores, &p.Resources.Memory, &p.UpdatedAt, &p.UpdatedBy,
		&p.SessionAgents.Chat, &p.SessionAgents.Plan)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProjectSettings{}, ErrNoProjectSettings
	}
	if err != nil {
		return ProjectSettings{}, err
	}
	p.DefaultMode = TaskMode(mode)
	return p, nil
}

// nonNil is names, or an empty list for nil: pgx sends a nil slice as
// NULL, which the NOT NULL reviewers column refuses.
func nonNil(names []string) []string {
	if names == nil {
		return []string{}
	}
	return names
}
