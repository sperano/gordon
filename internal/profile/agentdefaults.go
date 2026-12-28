package profile

// SessionOf is the project's ask Session (FanOut) that runs agent;
// false when none does ("" included). A project's Sessions each run
// another agent (ValidateAskSessions), so there is at most one.
func (p Project) SessionOf(agent string) (AskSession, bool) {
	if agent == "" {
		return AskSession{}, false
	}
	for _, s := range p.FanOut() {
		if s.Variant == agent {
			return s, true
		}
	}
	return AskSession{}, false
}

// AskSessionFor is the Session that answers for the agent settings
// levels, tried in order (the project's, then the global one): the
// Session of the first level one of the project's Sessions runs, else
// the project's ask_session; nil without an ask_session. A level naming
// no Session of the project ("", or an agent none runs) is skipped.
func (p Project) AskSessionFor(levels ...string) *AskSession {
	for _, agent := range levels {
		if s, ok := p.SessionOf(agent); ok {
			return &s
		}
	}
	return p.AskSession
}

// DefaultAgentOf is a project's implementation agent from its settings
// levels: the project's own (project, its settings row's), else the
// global one when it is a configured agent; "" for neither, which leaves
// the project's auto_assign_variant, then default_variant, to decide.
func (c Config) DefaultAgentOf(project, global string) string {
	if project != "" {
		return project
	}
	if c.IsAgent(global) {
		return global
	}
	return ""
}
