package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// ToolListAgents lists the configured agents and resource choices.
const ToolListAgents = "list_agents"

// RosterSettings reads the project and global settings list_agents'
// defaults come from (store.Store).
type RosterSettings interface {
	// ProjectSettings is a project's settings row;
	// store.ErrNoProjectSettings for a project without one.
	ProjectSettings(ctx context.Context, project string) (store.ProjectSettings, error)
	// ResourceDefaults are a project's cores and memory defaults at each
	// level: its settings', then the global settings'.
	ResourceDefaults(ctx context.Context, project string) (store.ResourceDefaultLevels, error)
	// AgentDefaults are a project's default agents at each level: its
	// settings', then the global settings'.
	AgentDefaults(ctx context.Context, project string) (store.AgentDefaultLevels, error)
}

// Roster is what list_agents reads: the trusted routing configuration
// (the variants, their runners, the default agents), the dispatch
// configuration's pieces (none without Kelos: no purpose and no choice)
// and the settings.
type Roster struct {
	Routing profile.Config
	// Purposes are the dispatch variants' purposes, by variant.
	Purposes map[string]string
	// Cores and Memory are the dispatch core_choices and memory_choices,
	// DefaultCores and DefaultMemory its default_cores and
	// default_memory.
	Cores                       map[string]int
	Memory                      map[string]string
	DefaultCores, DefaultMemory string
	Settings                    RosterSettings
}

// AgentRoster is list_agents' answer for one project.
type AgentRoster struct {
	Project string `json:"project"`
	// DefaultAgent is the agent a create_task or a subtask naming none
	// takes in Project: its settings' default_agent, else (no settings
	// row) the global settings' implementation agent when it is a
	// configured one, else its auto_assign_variant, else the routing
	// default_variant; "" for none.
	DefaultAgent string `json:"default_agent"`
	// DefaultEffort is the project settings' default_effort, which only
	// DefaultAgent takes, and only when the settings name it (a fallback
	// agent takes its own effort); "" for none.
	DefaultEffort string        `json:"default_effort,omitempty"`
	Agents        []RosterAgent `json:"agents"`
	Cores         CoresRoster   `json:"cores"`
	Memory        MemoryRoster  `json:"memory"`
}

// RosterAgent is one configured agent variant.
type RosterAgent struct {
	Name   string `json:"name"`
	Runner string `json:"runner"`
	Model  string `json:"model"`
	// Effort is the variant's own effort, Efforts those its runner
	// accepts.
	Effort  string   `json:"effort,omitempty"`
	Efforts []string `json:"efforts"`
	// Purpose is the dispatch configuration's one line on what the
	// variant is for; left out when it has none.
	Purpose string `json:"purpose,omitempty"`
}

// CoresRoster are the cores choices, by name, and the project's default.
type CoresRoster struct {
	Choices []CoresChoice `json:"choices"`
	Default string        `json:"default,omitempty"`
}

// CoresChoice is one core_choices entry: the CPU cores it requests.
type CoresChoice struct {
	Name  string `json:"name"`
	Cores int    `json:"cores"`
}

// MemoryRoster are the memory choices, by name, and the project's
// default.
type MemoryRoster struct {
	Choices []MemoryChoice `json:"choices"`
	Default string         `json:"default,omitempty"`
}

// MemoryChoice is one memory_choices entry: its memory limit.
type MemoryChoice struct {
	Name  string `json:"name"`
	Limit string `json:"limit"`
}

type listAgentsArgs struct {
	taskArgs
	Project string `json:"project"`
}

// listAgentsTool is list_agents' tools/list entry.
var listAgentsTool = readTool(ToolListAgents, "List agents", "The agents a task, subtask or create_task may "+
	"name (agent) and what each is for: each configured agent with its runner, model, effort, the efforts "+
	"its runner accepts and its purpose, the project's default agent (the one taken when none is named) and "+
	"default effort, and the cores and memory choices (create_subtasks' cores and memory) with the "+
	"project's defaults. The project is project's, else the task_id task's.", map[string]any{
	"project": map[string]any{"type": "string", "description": "A configured project's name; omitted: the task's project."},
})

func (s *Server) listAgents(ctx context.Context, own int64, raw json.RawMessage) (any, *toolError) {
	var a listAgentsArgs
	t, err := s.resolve(ctx, own, raw, &a)
	if err != nil {
		return nil, err
	}
	r := s.reads.Roster
	if r == nil {
		return nil, fail(ResultUnavailable, "the agent roster is unavailable here")
	}
	project := cmp.Or(a.Project, t.Row.Project)
	proj, ok := r.Routing.ProjectNamed(project)
	if !ok {
		return nil, fail(ResultNotFound, "project %q is not configured in Gordon", project)
	}
	settings, serr := r.Settings.ProjectSettings(ctx, project)
	if serr != nil && !errors.Is(serr, store.ErrNoProjectSettings) {
		return nil, s.unavailable("project settings", serr)
	}
	levels, lerr := r.Settings.ResourceDefaults(ctx, project)
	if lerr != nil {
		return nil, s.unavailable("resource defaults", lerr)
	}
	agents, aerr := r.Settings.AgentDefaults(ctx, project)
	if aerr != nil {
		return nil, s.unavailable("agent defaults", aerr)
	}
	return structured(r.roster(proj, settings, levels, agents.Global.Implementation)), nil
}

// roster is proj's answer from its settings (zero without a row),
// resource default levels and the global implementation agent.
func (r *Roster) roster(proj profile.Project, settings store.ProjectSettings, levels store.ResourceDefaultLevels,
	global string) AgentRoster {
	out := AgentRoster{Project: proj.Name, DefaultAgent: cmp.Or(r.Routing.DefaultAgentOf(settings.DefaultAgent, global),
		proj.AutoAssignVariant, r.Routing.DefaultVariant), Agents: r.agents(),
		Cores: CoresRoster{Choices: []CoresChoice{}}, Memory: MemoryRoster{Choices: []MemoryChoice{}}}
	if settings.DefaultAgent != "" {
		out.DefaultEffort = settings.DefaultEffort
	}
	for _, name := range slices.Sorted(maps.Keys(r.Cores)) {
		out.Cores.Choices = append(out.Cores.Choices, CoresChoice{Name: name, Cores: r.Cores[name]})
	}
	for _, name := range slices.Sorted(maps.Keys(r.Memory)) {
		out.Memory.Choices = append(out.Memory.Choices, MemoryChoice{Name: name, Limit: r.Memory[name]})
	}
	out.Cores.Default = firstChoice(r.Cores, levels.Project.Cores, levels.Global.Cores, r.DefaultCores)
	out.Memory.Default = firstChoice(r.Memory, levels.Project.Memory, levels.Global.Memory, r.DefaultMemory)
	return out
}

// agents are the routing configuration's variants, by name, each with
// its runner's efforts and its dispatch purpose.
func (r *Roster) agents() []RosterAgent {
	out := []RosterAgent{}
	for _, name := range slices.Sorted(maps.Keys(r.Routing.Variants)) {
		v := r.Routing.Variants[name]
		a := RosterAgent{Name: name, Runner: v.Runner, Model: v.Model, Effort: v.Effort,
			Efforts: slices.Clone(r.Routing.Runners[v.Runner].Efforts), Purpose: r.Purposes[name]}
		if a.Efforts == nil {
			a.Efforts = []string{}
		}
		out = append(out, a)
	}
	return out
}

// firstChoice is the first of names choices lists, as a run takes its
// default (the project's, the global one, the dispatch default, each
// skipped when unlisted); "" when it lists none.
func firstChoice[V any](choices map[string]V, names ...string) string {
	for _, name := range names {
		if _, ok := choices[name]; ok && name != "" {
			return name
		}
	}
	return ""
}
