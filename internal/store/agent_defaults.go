package store

import "context"

// SessionAgents are the chat and planning agents of the project or
// global settings: each the name of the agent of one of a project's ask
// Sessions, "" (NULL) for none. Chat answers a task's asks and the
// project chat, Plan a plan-now and an ask-first ask. A project's follows
// the global one, the global one leaves the project's ask_session to
// answer (profile.Project.AskSessionFor).
type SessionAgents struct {
	Chat string
	Plan string
}

// AgentDefaults are the default agents of the project or global
// settings: Implementation is the agent a new task takes when its
// creation names none, a project's its default_agent (never "" in a
// settings row), the global one what a project without a row takes and
// what the seed gives a new project's row; "" (NULL) for none.
type AgentDefaults struct {
	Implementation string
	SessionAgents
}

// AgentDefaultLevels are a project's default agents at each level a
// reader tries them, in order: the project's settings' (none without a
// settings row), then the global settings'. The reader skips a name the
// configuration no longer runs for the next level, so the store does not
// resolve one level over the other.
type AgentDefaultLevels struct {
	Project AgentDefaults
	Global  AgentDefaults
}

// AgentDefaults reads project's default agents at each level: its
// settings', "" when it has no settings row or the row sets none, and the
// global ones.
func (s *Store) AgentDefaults(ctx context.Context, project string) (AgentDefaultLevels, error) {
	var d AgentDefaultLevels
	err := s.pool.QueryRow(ctx, `SELECT
			coalesce((SELECT default_agent FROM project_settings WHERE project = $1), ''),
			coalesce((SELECT chat_agent FROM project_settings WHERE project = $1), ''),
			coalesce((SELECT plan_agent FROM project_settings WHERE project = $1), ''),
			coalesce((SELECT default_agent FROM global_settings), ''),
			coalesce((SELECT chat_agent FROM global_settings), ''),
			coalesce((SELECT plan_agent FROM global_settings), '')`, project).Scan(
		&d.Project.Implementation, &d.Project.Chat, &d.Project.Plan,
		&d.Global.Implementation, &d.Global.Chat, &d.Global.Plan)
	return d, err
}
