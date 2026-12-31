package graph

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/settings"
	"github.com/sperano/gordon/internal/store"
)

// ErrNoSettings refuses an edit of a project the worker has not seeded
// yet: only the seed creates a project's settings.
var ErrNoSettings = errors.New("project has no settings yet: the worker seeds them when it starts")

// ErrSettingsChanged refuses an edit of settings somebody edited since
// the editor read them.
var ErrSettingsChanged = errors.New("the settings were edited since you read them: reload, then edit again")

// SettingsRows is the most rows projectSettings reads: the settings row
// and the ask lane's last ask and reply.
const SettingsRows = 3

// settingsModes are the schema's mode of each mode a default may be.
func settingsModes() []TaskMode {
	out := make([]TaskMode, len(settings.Modes))
	for i, m := range settings.Modes {
		out[i] = modeEnum(string(m))
	}
	return out
}

// reviewerNames are the configured reviewers, the common ones in their
// order then the stack reviewers by name, each once.
func reviewerNames(cfg profile.Config) []string {
	out := []string{}
	for _, rv := range cfg.CommonReviewer {
		if !slices.Contains(out, rv.Name) {
			out = append(out, rv.Name)
		}
	}
	var stack []string
	for _, rv := range cfg.StackReviewers {
		if !slices.Contains(out, rv.Name) && !slices.Contains(stack, rv.Name) {
			stack = append(stack, rv.Name)
		}
	}
	slices.Sort(stack)
	return append(out, stack...)
}

// projectNames are the configured projects' names, each once, in the
// configuration's order.
func (r *Resolver) projectNames() []string {
	out := make([]string, 0, len(r.Routing.Projects))
	for _, p := range r.Routing.Projects {
		if !slices.Contains(out, p.Name) {
			out = append(out, p.Name)
		}
	}
	return out
}

// settingsProject is the configured project the settings page shows:
// the one named, else the first; ok is false when none is configured.
func (r *Resolver) settingsProject(project *string) (proj profile.Project, ok bool, err error) {
	if project == nil {
		if len(r.Routing.Projects) == 0 {
			return profile.Project{}, false, nil
		}
		return r.Routing.Projects[0], true, nil
	}
	if proj, ok = r.Routing.ProjectNamed(*project); !ok {
		return profile.Project{}, false, ErrUnknownProject
	}
	return proj, true, nil
}

// projectSettings is the settings page of a configured project (the
// first for nil); nil when no project is configured.
func (r *Resolver) projectSettings(ctx context.Context, project *string) (*ProjectSettingsPage, error) {
	proj, ok, err := r.settingsProject(project)
	if err != nil || !ok {
		return nil, err
	}
	off, err := r.offAccounts(ctx)
	if err != nil {
		return nil, err
	}
	page := &ProjectSettingsPage{Project: proj.Name, Repository: proj.Repository, Workspace: proj.Workspace,
		Projects: r.projectNames(), Agents: r.agents(off), Modes: settingsModes(), Reviewers: reviewerNames(r.Routing),
		MaxConcurrencySlots: settings.MaxConcurrencySlots, ColorPresets: slices.Clone(settings.ColorPresets)}
	p, err := r.Store.ProjectSettings(ctx, proj.Name)
	switch {
	case errors.Is(err, store.ErrNoProjectSettings):
	case err != nil:
		return nil, err
	default:
		if page.Settings, err = settingsOf(p); err != nil {
			return nil, err
		}
	}
	if page.AskLane, err = r.askLane(ctx, proj); err != nil {
		return nil, err
	}
	if err := r.answeringSessions(ctx, proj, page); err != nil {
		return nil, err
	}
	return page, nil
}

// settingsOf is a stored row as the schema's settings; an error for a
// mode the schema lacks.
func settingsOf(p store.ProjectSettings) (*ProjectSettings, error) {
	mode := modeEnum(string(p.DefaultMode))
	if !mode.IsValid() {
		return nil, fmt.Errorf("project %s: unknown default mode %q", p.Project, p.DefaultMode)
	}
	reviewers := p.Reviewers
	if reviewers == nil {
		reviewers = []string{}
	}
	return &ProjectSettings{Project: p.Project, Color: p.Color, DefaultAgent: p.DefaultAgent, DefaultMode: mode,
		DefaultEffort: optional(p.DefaultEffort), Reviewers: reviewers, ConcurrencySlots: p.ConcurrencySlots,
		FixSuggestions: p.FixSuggestions, AutoMerge: p.AutoMerge, ResourceDefaults: resourceDefaultsOf(p.Resources),
		SessionAgents: sessionAgentsOf(p.SessionAgents), UpdatedAt: p.UpdatedAt, UpdatedBy: optional(p.UpdatedBy)}, nil
}

// askLane is proj's ask lane with its last exchange; nil without one.
func (r *Resolver) askLane(ctx context.Context, proj profile.Project) (*AskLane, error) {
	a := proj.AskSession
	if a == nil {
		return nil, nil
	}
	act, err := r.Store.AskActivity(ctx, proj.Name, a.Name)
	if err != nil {
		return nil, err
	}
	return &AskLane{Session: a.Name, Agent: a.Variant, TurnTimeoutSeconds: int(a.TurnTimeout() / time.Second),
		LastAsk: askTurn(act.LastAsk, false), LastReply: askTurn(act.LastReply, true)}, nil
}

// askTurn is a recorded turn; a reply's status is what follows "ask" in
// its detail, none for a completed one.
func askTurn(t *store.AskTurn, reply bool) *AskTurn {
	if t == nil {
		return nil
	}
	out := &AskTurn{Task: ID(t.Task), At: t.At}
	if _, status, ok := strings.Cut(t.Detail, " "); reply && ok {
		out.Status = optional(status)
	}
	return out
}

// updateProjectSettings replaces a configured project's settings through
// settings.Apply, the /v2/ settings route's path, as the owner's edit:
// only when unchanged since ifUpdatedAt, when it is given. Its cores and
// memory defaults, which settings.Apply does not check, must name
// configured choices (ErrUnknownChoice); its chat and planning agents,
// when it gives them, are checked there against the project's Sessions.
func (r *Resolver) updateProjectSettings(ctx context.Context, project string, in ProjectSettingsInput, ifUpdatedAt *time.Time) (*ProjectSettings, error) {
	if _, ok := r.Routing.ProjectNamed(project); !ok {
		return nil, ErrUnknownProject
	}
	resources, err := r.Choices.resourceDefaultsEdit(in.ResourceDefaults)
	if err != nil {
		return nil, err
	}
	p := store.ProjectSettings{Project: project, DefaultAgent: in.DefaultAgent, DefaultMode: store.TaskMode(modeName(in.DefaultMode)),
		DefaultEffort: deref(in.DefaultEffort), Reviewers: in.Reviewers, ConcurrencySlots: in.ConcurrencySlots,
		FixSuggestions: in.FixSuggestions, AutoMerge: in.AutoMerge, Resources: resources,
		SessionAgents: sessionAgentsEdit(in.SessionAgents), UpdatedBy: r.Owner}
	update := r.Store.UpdateProjectSettingsPreservingColor
	if in.Color != nil {
		p.Color = *in.Color
		update = r.Store.UpdateProjectSettings
	}
	if ifUpdatedAt != nil && in.Color != nil {
		update = func(ctx context.Context, p store.ProjectSettings) (store.ProjectSettings, error) {
			return r.Store.UpdateProjectSettingsIf(ctx, p, *ifUpdatedAt)
		}
	} else if ifUpdatedAt != nil {
		update = func(ctx context.Context, p store.ProjectSettings) (store.ProjectSettings, error) {
			return r.Store.UpdateProjectSettingsPreservingColorIf(ctx, p, *ifUpdatedAt)
		}
	}
	got, err := settings.Apply(ctx, r.Routing, p, update)
	switch {
	case errors.Is(err, store.ErrNoProjectSettings):
		return nil, ErrNoSettings
	case errors.Is(err, store.ErrSettingsChanged):
		return nil, ErrSettingsChanged
	case err != nil:
		return nil, err
	}
	return settingsOf(got)
}

// globalSettings are the settings that are no project's.
func (r *Resolver) globalSettings(ctx context.Context) (*GlobalSettings, error) {
	g, err := r.Store.GlobalSettings(ctx)
	if err != nil {
		return nil, err
	}
	return r.globalSettingsOf(g), nil
}

// updateGlobalSettings replaces the settings that are no project's, as
// the owner's edit; its cores and memory defaults must name configured
// choices (ErrUnknownChoice), its accounts each once
// (ErrDuplicateAccount) and as settings.ValidateAccounts checks them,
// its default agents configured ones (settings.ValidateAgentDefaults).
func (r *Resolver) updateGlobalSettings(ctx context.Context, in GlobalSettingsInput) (*GlobalSettings, error) {
	resources, err := r.Choices.resourceDefaultsEdit(in.ResourceDefaults)
	if err != nil {
		return nil, err
	}
	accounts, err := accountSettingsEdit(in.Accounts)
	if err != nil {
		return nil, err
	}
	if err := settings.ValidateAccounts(r.Routing, accounts); err != nil {
		return nil, err
	}
	agents := agentDefaultsEdit(in.AgentDefaults)
	if agents != nil {
		if err := settings.ValidateAgentDefaults(r.Routing, *agents); err != nil {
			return nil, err
		}
	}
	g, err := r.Store.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: in.AutoMerge, Resources: resources,
		Accounts: accounts, Agents: agents, UpdatedBy: r.Owner})
	if err != nil {
		return nil, err
	}
	return r.globalSettingsOf(g), nil
}

// globalSettingsOf is a stored global settings row as the schema's, with
// the configured choices its defaults may name, the deployment's
// defaults marked.
func (r *Resolver) globalSettingsOf(g store.GlobalSettings) *GlobalSettings {
	return &GlobalSettings{AutoMerge: g.AutoMerge, AutoMergeConfigured: r.autoMergeOn(),
		ResourceDefaults: resourceDefaultsOf(g.Resources), CoreChoices: r.Choices.coreChoices(),
		MemoryChoices: r.Choices.memoryChoices(), Accounts: r.accountSettingsOf(g.Accounts),
		AgentDefaults: agentDefaultsOf(g.Agents), Agents: r.agentNames(),
		DefaultVariant: r.Routing.DefaultVariant, UpdatedAt: g.UpdatedAt,
		UpdatedBy: optional(g.UpdatedBy)}
}
