package settings

import (
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// ErrInvalidGlobal wraps every refusal of ValidateAgentDefaults.
var ErrInvalidGlobal = errors.New("invalid global settings")

// validSessionAgents refuses a project's chat or planning agent that no
// ask Session of the project runs ("" follows the global setting): only
// a Session can answer, and the routing configuration names them.
func validSessionAgents(cfg profile.Config, project string, a store.SessionAgents) error {
	proj, _ := cfg.ProjectNamed(project)
	for _, f := range []struct{ field, agent string }{{"chat_agent", a.Chat}, {"plan_agent", a.Plan}} {
		if _, ok := proj.SessionOf(f.agent); f.agent != "" && !ok {
			return fmt.Errorf("%w: %s %q: no ask Session of %s runs it (it runs %q)", ErrInvalid, f.field, f.agent,
				project, SessionAgentNames(proj))
		}
	}
	return nil
}

// SessionAgentNames are the agents proj's ask Sessions run, in the
// routing configuration's order (ask_session, then fan_out_sessions): the
// chat and planning agents it may set.
func SessionAgentNames(proj profile.Project) []string {
	out := []string{}
	for _, s := range proj.FanOut() {
		out = append(out, s.Variant)
	}
	return out
}

// ValidateAgentDefaults refuses a global default agent that is not a
// configured agent ("" for none); every refusal wraps ErrInvalidGlobal
// and names the field. A global chat or planning agent need not run a
// Session of every project: a project whose Sessions do not run it
// skips it (profile.Project.AskSessionFor).
func ValidateAgentDefaults(cfg profile.Config, a store.AgentDefaults) error {
	for _, f := range []struct{ field, agent string }{{"default_agent", a.Implementation}, {"chat_agent", a.Chat},
		{"plan_agent", a.Plan}} {
		if f.agent != "" && !cfg.IsAgent(f.agent) {
			return fmt.Errorf("%w: %s %q is not a configured agent", ErrInvalidGlobal, f.field, f.agent)
		}
	}
	return nil
}
