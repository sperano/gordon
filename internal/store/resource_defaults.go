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

// ResourceDefaults reads project's cores and memory defaults as a run
// takes them: each the project's setting, else the global one, "" when
// neither sets it (or the project has no settings row).
func (s *Store) ResourceDefaults(ctx context.Context, project string) (ResourceDefaults, error) {
	var d ResourceDefaults
	err := s.pool.QueryRow(ctx, `SELECT `+resourceDefaultsOf("$1::text"), project).Scan(&d.Cores, &d.Memory)
	return d, err
}

// resourceDefaultsOf are the select-list items reading the cores then
// the memory default of the project the SQL expression project names:
// its setting, else the global one, else the empty string, which a NULL
// project (no task row) always reads.
func resourceDefaultsOf(project string) string {
	return `CASE WHEN ` + project + ` IS NULL THEN '' ELSE
			coalesce((SELECT default_cores FROM project_settings WHERE project = ` + project + `),
				(SELECT default_cores FROM global_settings), '') END,
		CASE WHEN ` + project + ` IS NULL THEN '' ELSE
			coalesce((SELECT default_memory FROM project_settings WHERE project = ` + project + `),
				(SELECT default_memory FROM global_settings), '') END`
}
