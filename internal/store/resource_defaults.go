package store

import "context"

// ResourceDefaults are the cores and memory defaults of the project or
// global settings: each the name of a core_choices / memory_choices
// choice of the dispatch configuration a task's runs take when its row
// chooses none, "" (NULL) for none: a project's follows the global one,
// the global one the dispatch configuration's default_cores and
// default_memory.
type ResourceDefaults struct {
	Cores  string
	Memory string
}

// ResourceDefaultLevels are a project's cores and memory defaults at
// each level a run tries them, in order: the project's settings' (none
// without a settings row), then the global settings'. The reader skips a
// name the dispatch configuration no longer lists for the next level, so
// the store does not resolve one level over the other.
type ResourceDefaultLevels struct {
	Project ResourceDefaults
	Global  ResourceDefaults
}

// ResourceDefaults reads project's cores and memory defaults at each
// level: its settings', "" when it has no settings row or the row sets
// none, and the global ones.
func (s *Store) ResourceDefaults(ctx context.Context, project string) (ResourceDefaultLevels, error) {
	var d ResourceDefaultLevels
	err := s.pool.QueryRow(ctx, `SELECT `+resourceDefaultsOf("$1::text"), project).Scan(
		&d.Project.Cores, &d.Project.Memory, &d.Global.Cores, &d.Global.Memory)
	return d, err
}

// resourceDefaultsOf are the select-list items reading the cores then
// the memory default of the project the SQL expression project names,
// then the global cores and memory defaults: each the empty string for
// NULL, all four for a NULL project (no task row).
func resourceDefaultsOf(project string) string {
	level := func(query string) string {
		return `CASE WHEN ` + project + ` IS NULL THEN '' ELSE coalesce((` + query + `), '') END`
	}
	return level(`SELECT default_cores FROM project_settings WHERE project = `+project) + `,
		` + level(`SELECT default_memory FROM project_settings WHERE project = `+project) + `,
		` + level(`SELECT default_cores FROM global_settings`) + `,
		` + level(`SELECT default_memory FROM global_settings`)
}
