package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// fakeRosterSettings serves settings rows and resource default levels by
// project, as the store does: a project without a row is
// store.ErrNoProjectSettings.
type fakeRosterSettings struct {
	rows      map[string]store.ProjectSettings
	levels    map[string]store.ResourceDefaultLevels
	rowErr    error
	levelsErr error
	// global is the global implementation agent, agentsErr the default
	// agents' read failure.
	global    string
	agentsErr error
}

// AgentDefaults are a project's row's agent and the global one.
func (f *fakeRosterSettings) AgentDefaults(_ context.Context, project string) (store.AgentDefaultLevels, error) {
	if f.agentsErr != nil {
		return store.AgentDefaultLevels{}, f.agentsErr
	}
	return store.AgentDefaultLevels{Project: store.AgentDefaults{Implementation: f.rows[project].DefaultAgent},
		Global: store.AgentDefaults{Implementation: f.global}}, nil
}

func (f *fakeRosterSettings) ProjectSettings(_ context.Context, project string) (store.ProjectSettings, error) {
	if f.rowErr != nil {
		return store.ProjectSettings{}, f.rowErr
	}
	row, ok := f.rows[project]
	if !ok {
		return store.ProjectSettings{}, store.ErrNoProjectSettings
	}
	return row, nil
}

func (f *fakeRosterSettings) ResourceDefaults(_ context.Context, project string) (store.ResourceDefaultLevels, error) {
	return f.levels[project], f.levelsErr
}

// rosterRouting has two runners and three variants, gordon's project
// assigning one and notes none.
func rosterRouting() profile.Config {
	return profile.Config{DefaultVariant: "claude-sonnet",
		Runners: map[string]profile.Runner{
			"claude": {Efforts: []string{"low", "high"}},
			"codex":  {},
		},
		Variants: map[string]profile.Variant{
			"claude-sonnet": {Runner: "claude", Model: "sonnet", Effort: "high"},
			"claude-opus":   {Runner: "claude", Model: "opus"},
			"codex":         {Runner: "codex", Model: "gpt"},
		},
		Projects: []profile.Project{{Name: "gordon", AutoAssignVariant: "claude-opus"}, {Name: "notes"}},
	}
}

// rosterDispatch gives two variants a purpose and lists the choices
// unsorted, with dispatch defaults.
func rosterDispatch() *Roster {
	return &Roster{
		Purposes:     map[string]string{"claude-opus": "Hard Go work", "claude-sonnet": "Routine work"},
		Cores:        map[string]int{"4": 4, "2": 2},
		Memory:       map[string]string{"8": "8Gi", "16": "16Gi"},
		DefaultCores: "2", DefaultMemory: "8",
	}
}

// withRoster serves d's dispatch pieces (none when nil) with
// rosterRouting and s.
func withRoster(f *fixture, d *Roster, s *fakeRosterSettings) *fixture {
	r := Roster{}
	if d != nil {
		r = *d
	}
	r.Routing, r.Settings = rosterRouting(), s
	f.server.reads.Roster = &r
	return f
}

func callRoster(t *testing.T, f *fixture, args string) AgentRoster {
	t.Helper()
	r := f.call(ToolListAgents, args)
	var out AgentRoster
	if err := json.Unmarshal(r.StructuredContent, &out); r.IsError || err != nil {
		t.Fatalf("list_agents %+v, %v", r, err)
	}
	return out
}

// wantAgents are rosterRouting's agents, by name, with rosterDispatch's
// purposes when purposes is true.
func wantAgents(purposes bool) []RosterAgent {
	out := []RosterAgent{
		{Name: "claude-opus", Runner: "claude", Model: "opus", Efforts: []string{"low", "high"}},
		{Name: "claude-sonnet", Runner: "claude", Model: "sonnet", Effort: "high", Efforts: []string{"low", "high"}},
		{Name: "codex", Runner: "codex", Model: "gpt", Efforts: []string{}},
	}
	if purposes {
		out[0].Purpose, out[1].Purpose = "Hard Go work", "Routine work"
	}
	return out
}

// TestListAgentsAnswersTheTaskProjectsRoster: the own task's project
// (gordon): every agent by name with its runner's efforts and its
// purpose, the settings' default agent and effort, the choices by name,
// the project's listed cores default and, its memory default unlisted,
// the global one.
func TestListAgentsAnswersTheTaskProjectsRoster(t *testing.T) {
	settings := &fakeRosterSettings{
		rows: map[string]store.ProjectSettings{"gordon": {DefaultAgent: "codex", DefaultEffort: "low"}},
		levels: map[string]store.ResourceDefaultLevels{"gordon": {
			Project: store.ResourceDefaults{Cores: "4", Memory: "32"},
			Global:  store.ResourceDefaults{Cores: "2", Memory: "16"},
		}},
	}
	got := callRoster(t, withRoster(newFixture(t), rosterDispatch(), settings), `{}`)
	want := AgentRoster{Project: "gordon", DefaultAgent: "codex", DefaultEffort: "low", Agents: wantAgents(true),
		Cores:  CoresRoster{Choices: []CoresChoice{{"2", 2}, {"4", 4}}, Default: "4"},
		Memory: MemoryRoster{Choices: []MemoryChoice{{"16", "16Gi"}, {"8", "8Gi"}}, Default: "16"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("list_agents = %+v, want %+v", got, want)
	}
}

// TestListAgentsDefaults: without a settings row the project's
// auto_assign_variant, else the routing default_variant, is the default
// agent, with no default effort; with no settings level listed, the
// dispatch defaults are the cores and memory defaults.
func TestListAgentsDefaults(t *testing.T) {
	for _, c := range []struct{ project, agent string }{{"gordon", "claude-opus"}, {"notes", "claude-sonnet"}} {
		f := withRoster(newFixture(t), rosterDispatch(), &fakeRosterSettings{})
		got := callRoster(t, f, `{"project":"`+c.project+`"}`)
		if got.Project != c.project || got.DefaultAgent != c.agent || got.DefaultEffort != "" ||
			got.Cores.Default != "2" || got.Memory.Default != "8" {
			t.Errorf("list_agents(%s) = %+v, want agent %s, cores 2, memory 8", c.project, got, c.agent)
		}
	}
}

// TestListAgentsTakesTheGlobalAgent: a project without a settings row
// takes the global implementation agent over its auto_assign_variant,
// with no effort; one the routing lacks is skipped, and a row's own
// agent wins.
func TestListAgentsTakesTheGlobalAgent(t *testing.T) {
	for _, c := range []struct {
		name   string
		rows   map[string]store.ProjectSettings
		global string
		want   string
	}{
		{"no row", nil, "codex", "codex"},
		{"no row, global not configured", nil, "retired", "claude-opus"},
		{"a row", map[string]store.ProjectSettings{"gordon": {DefaultAgent: "claude-sonnet"}}, "codex", "claude-sonnet"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := withRoster(newFixture(t), rosterDispatch(), &fakeRosterSettings{rows: c.rows, global: c.global})
			if got := callRoster(t, f, `{}`); got.DefaultAgent != c.want || got.DefaultEffort != "" {
				t.Errorf("list_agents = %+v, want agent %s and no effort", got, c.want)
			}
		})
	}
}

// TestListAgentsEffortOnlyForTheSettingsAgent: a settings row with a
// default_effort but no default_agent gives the fallback agent no
// effort, as create_task gives it none, and the answer carries no
// default_effort key; an agent without a purpose carries no purpose key.
func TestListAgentsEffortOnlyForTheSettingsAgent(t *testing.T) {
	settings := &fakeRosterSettings{rows: map[string]store.ProjectSettings{"gordon": {DefaultEffort: "high"}}}
	r := withRoster(newFixture(t), rosterDispatch(), settings).call(ToolListAgents, `{}`)
	var raw map[string]any
	if err := json.Unmarshal(r.StructuredContent, &raw); r.IsError || err != nil {
		t.Fatalf("list_agents %+v, %v", r, err)
	}
	if raw["default_agent"] != "claude-opus" {
		t.Errorf("default_agent = %v, want claude-opus", raw["default_agent"])
	}
	if v, ok := raw["default_effort"]; ok {
		t.Errorf("default_effort = %v, want no key", v)
	}
	agents, _ := raw["agents"].([]any)
	if len(agents) != 3 {
		t.Fatalf("agents = %v, want 3", raw["agents"])
	}
	codex, _ := agents[2].(map[string]any)
	if codex["name"] != "codex" {
		t.Fatalf("agents[2] = %v, want codex", codex)
	}
	for _, key := range []string{"purpose", "effort"} {
		if v, ok := codex[key]; ok {
			t.Errorf("codex %s = %v, want no key", key, v)
		}
	}
}

// TestListAgentsWithoutADefaultChoice: no listed level and no dispatch
// default leaves the cores and memory defaults out.
func TestListAgentsWithoutADefaultChoice(t *testing.T) {
	d := rosterDispatch()
	d.DefaultCores, d.DefaultMemory = "", ""
	r := withRoster(newFixture(t), d, &fakeRosterSettings{}).call(ToolListAgents, `{}`)
	var raw struct{ Cores, Memory map[string]any }
	if err := json.Unmarshal(r.StructuredContent, &raw); err != nil {
		t.Fatal(err)
	}
	for key, got := range map[string]map[string]any{"cores": raw.Cores, "memory": raw.Memory} {
		if _, ok := got["default"]; ok || got["choices"] == nil {
			t.Errorf("%s = %v, want choices and no default", key, got)
		}
	}
}

// TestListAgentsWithoutDispatch: a worker without Kelos lists the agents
// without purposes and no choice.
func TestListAgentsWithoutDispatch(t *testing.T) {
	got := callRoster(t, withRoster(newFixture(t), nil, &fakeRosterSettings{}), `{}`)
	want := AgentRoster{Project: "gordon", DefaultAgent: "claude-opus", Agents: wantAgents(false),
		Cores: CoresRoster{Choices: []CoresChoice{}}, Memory: MemoryRoster{Choices: []MemoryChoice{}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("list_agents = %+v, want %+v", got, want)
	}
}

// TestListAgentsReadsARelatedTasksProject: task_id names the project of a
// related task; an unrelated one is refused as every read is.
func TestListAgentsReadsARelatedTasksProject(t *testing.T) {
	f := withRoster(newFixture(t), rosterDispatch(), &fakeRosterSettings{})
	f.store.rows[8] = store.TaskRow{ID: 8, Project: "notes"}
	f.store.relations[ownTask][0].Row = f.store.rows[8]
	if got := callRoster(t, f, `{"task_id":8}`); got.Project != "notes" {
		t.Fatalf("project = %q, want notes", got.Project)
	}
	if got := f.callError(ToolListAgents, `{"task_id":10}`); got != "task 10 is neither your task nor directly related to it" {
		t.Fatalf("unrelated task: %q", got)
	}
}

// TestListAgentsAsk: an ask token reads the roster of any task's project.
func TestListAgentsAsk(t *testing.T) {
	f := withRoster(newAskFixture(t), rosterDispatch(), &fakeRosterSettings{})
	f.store.rows[10] = store.TaskRow{ID: 10, Project: "notes"}
	if got := callRoster(t, f, `{"task_id":10}`); got.Project != "notes" || got.DefaultAgent != "claude-sonnet" {
		t.Fatalf("list_agents = %+v, want notes' roster", got)
	}
}

// TestListAgentsRefusals: an unconfigured project is not found, a worker
// without a roster or failing settings reads unavailable.
func TestListAgentsRefusals(t *testing.T) {
	boom := errors.New("boom")
	cases := map[string]struct {
		settings *fakeRosterSettings
		noRoster bool
		args     string
		want     string
	}{
		"unknown project": {settings: &fakeRosterSettings{}, args: `{"project":"wiki"}`,
			want: `project "wiki" is not configured in Gordon`},
		"no roster":        {noRoster: true, args: `{}`, want: "the agent roster is unavailable here"},
		"settings failing": {settings: &fakeRosterSettings{rowErr: boom}, args: `{}`, want: "project settings unavailable, retry later"},
		"defaults failing": {settings: &fakeRosterSettings{levelsErr: boom}, args: `{}`,
			want: "resource defaults unavailable, retry later"},
		"agents failing": {settings: &fakeRosterSettings{agentsErr: boom}, args: `{}`,
			want: "agent defaults unavailable, retry later"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			if !c.noRoster {
				withRoster(f, rosterDispatch(), c.settings)
			}
			if got := f.callError(ToolListAgents, c.args); got != c.want {
				t.Fatalf("list_agents(%s) = %q, want %q", c.args, got, c.want)
			}
		})
	}
}
