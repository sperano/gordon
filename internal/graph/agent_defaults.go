package graph

import (
	"context"
	"maps"
	"slices"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// sessionAgentsOf are a stored row's chat and planning agents as the
// schema's, each null for none.
func sessionAgentsOf(a *store.SessionAgents) *SessionAgents {
	if a == nil {
		return &SessionAgents{}
	}
	return &SessionAgents{Chat: optional(a.Chat), Plan: optional(a.Plan)}
}

// agentDefaultsOf are the stored global default agents as the schema's,
// each null for none.
func agentDefaultsOf(a *store.AgentDefaults) *AgentDefaults {
	if a == nil {
		return &AgentDefaults{}
	}
	return &AgentDefaults{Implementation: optional(a.Implementation), Chat: optional(a.Chat), Plan: optional(a.Plan)}
}

// sessionAgentsEdit is an edit's chat and planning agents; nil (the
// stored ones kept) when it gives none.
func sessionAgentsEdit(in *SessionAgentsInput) *store.SessionAgents {
	if in == nil {
		return nil
	}
	return &store.SessionAgents{Chat: deref(in.Chat), Plan: deref(in.Plan)}
}

// agentDefaultsEdit is an edit's global default agents; nil (the stored
// ones kept) when it gives none.
func agentDefaultsEdit(in *AgentDefaultsInput) *store.AgentDefaults {
	if in == nil {
		return nil
	}
	return &store.AgentDefaults{Implementation: deref(in.Implementation),
		SessionAgents: store.SessionAgents{Chat: deref(in.Chat), Plan: deref(in.Plan)}}
}

// agentNames are the configured agents, by name.
func (r *Resolver) agentNames() []string {
	return slices.Sorted(maps.Keys(r.Routing.Variants))
}

// sessionChoice is Session s as the schema's choice; nil for none.
func sessionChoice(s *profile.AskSession) *AskSessionChoice {
	if s == nil {
		return nil
	}
	return &AskSessionChoice{Session: s.Name, Agent: s.Variant}
}

// askSessions are proj's ask Sessions, in the configuration's order.
func askSessions(proj profile.Project) []AskSessionChoice {
	out := []AskSessionChoice{}
	for _, s := range proj.FanOut() {
		out = append(out, AskSessionChoice{Session: s.Name, Agent: s.Variant})
	}
	return out
}

// answeringSessions fill page with proj's ask Sessions and the ones
// that answer its asks and its planning now, as the router picks them
// from the settings levels (profile.Project.AskSessionFor).
func (r *Resolver) answeringSessions(ctx context.Context, proj profile.Project, page *ProjectSettingsPage) error {
	page.Sessions = askSessions(proj)
	if proj.AskSession == nil {
		return nil
	}
	levels, err := r.Store.AgentDefaults(ctx, proj.Name)
	if err != nil {
		return err
	}
	page.ChatSession = sessionChoice(proj.AskSessionFor(levels.Project.Chat, levels.Global.Chat))
	page.PlanSession = sessionChoice(proj.AskSessionFor(levels.Project.Plan, levels.Global.Plan))
	return nil
}

// chatSession is the Session that answers proj's chat now; nil without
// an ask Session.
func (r *Resolver) chatSession(ctx context.Context, proj profile.Project) (*profile.AskSession, error) {
	if proj.AskSession == nil {
		return nil, nil
	}
	levels, err := r.Store.AgentDefaults(ctx, proj.Name)
	if err != nil {
		return nil, err
	}
	return proj.AskSessionFor(levels.Project.Chat, levels.Global.Chat), nil
}
