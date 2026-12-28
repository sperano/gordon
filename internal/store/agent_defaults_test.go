package store_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// agentDefaultsMigration adds the global default agents and the
// projects' chat and planning agents.
const agentDefaultsMigration = "202612282247_agent_defaults.sql"

// TestMigrateAgentDefaults: a database migrated up to the agent defaults
// applies them on top: the global row and an existing project set none,
// so the configuration still decides.
func TestMigrateAgentDefaults(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, agentDefaultsMigration); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots)
		VALUES ('gordon', 'claude-opus', 'do', 1)`)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if g, err := s.GlobalSettings(ctx); err != nil || !reflect.DeepEqual(g.Agents, &store.AgentDefaults{}) {
		t.Fatalf("GlobalSettings = %+v, %v; want no default agent", g, err)
	}
	if p, err := s.ProjectSettings(ctx, "gordon"); err != nil || !reflect.DeepEqual(p.SessionAgents, &store.SessionAgents{}) {
		t.Fatalf("ProjectSettings = %+v, %v; want no chat or planning agent", p, err)
	}
	want := store.AgentDefaultLevels{Project: store.AgentDefaults{Implementation: "claude-opus"}}
	if d, err := s.AgentDefaults(ctx, "gordon"); err != nil || d != want {
		t.Fatalf("AgentDefaults = %+v, %v; want %+v", d, err, want)
	}
}

// TestAgentDefaultsRefuseAnEmptyName: "" is stored as NULL, never as
// an empty name.
func TestAgentDefaultsRefuseAnEmptyName(t *testing.T) {
	_, dbURL := storetest.Open(t)
	storetest.Exec(t, dbURL, `INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots)
		VALUES ('gordon', 'claude-opus', 'do', 1)`)
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx) //nolint:errcheck // a test connection
	for _, q := range []string{`UPDATE global_settings SET default_agent = ''`, `UPDATE global_settings SET chat_agent = ''`,
		`UPDATE global_settings SET plan_agent = ''`, `UPDATE project_settings SET chat_agent = ''`,
		`UPDATE project_settings SET plan_agent = ''`} {
		_, err := conn.Exec(ctx, q)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != settingsCheckViolation {
			t.Errorf("%s = %v, want a check violation", q, err)
		}
	}
}

// setGlobalAgents writes the global default agents, failing the test on
// an error.
func setGlobalAgents(t *testing.T, s *store.Store, a store.AgentDefaults) store.GlobalSettings {
	t.Helper()
	g, err := s.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: true, Agents: &a, UpdatedBy: settingsEditor})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// TestUpdateSettingsAgentDefaults: an edit with agents writes them (""
// storing NULL), one without keeps the stored ones, for the global and
// the project settings alike; and the levels read them back.
func TestUpdateSettingsAgentDefaults(t *testing.T) {
	s, _ := storetest.Open(t)
	global := store.AgentDefaults{Implementation: "gpt-sol", SessionAgents: store.SessionAgents{Chat: "claude-fable",
		Plan: "claude-opus"}}
	if g := setGlobalAgents(t, s, global); !reflect.DeepEqual(g.Agents, &global) {
		t.Fatalf("stored %+v, want %+v", g.Agents, global)
	}
	g, err := s.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: false, UpdatedBy: settingsEditor})
	if err != nil || !reflect.DeepEqual(g.Agents, &global) || g.AutoMerge {
		t.Fatalf("edit without agents = %+v, %v; want %+v kept, auto merge off", g, err, global)
	}
	global = store.AgentDefaults{SessionAgents: store.SessionAgents{Chat: "claude-fable"}}
	if g := setGlobalAgents(t, s, global); !reflect.DeepEqual(g.Agents, &global) {
		t.Fatalf("stored %+v, want only the chat agent", g.Agents)
	}
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings()}); err != nil {
		t.Fatal(err)
	}
	edit := gordonEdit()
	edit.SessionAgents = &store.SessionAgents{Plan: "gpt-sol"}
	if p, err := s.UpdateProjectSettings(ctx, edit); err != nil || !reflect.DeepEqual(p.SessionAgents, edit.SessionAgents) {
		t.Fatalf("UpdateProjectSettings = %+v, %v; want %+v", p, err, *edit.SessionAgents)
	}
	kept := *edit.SessionAgents
	edit.SessionAgents, edit.ConcurrencySlots = nil, 5
	p, err := s.UpdateProjectSettingsPreservingColor(ctx, edit)
	if err != nil || !reflect.DeepEqual(p.SessionAgents, &kept) || p.ConcurrencySlots != 5 {
		t.Fatalf("edit without agents = %+v, %v; want %+v kept, 5 slots", p, err, kept)
	}
	edit.SessionAgents = &store.SessionAgents{Chat: "claude-opus"}
	if p, err := s.UpdateProjectSettingsIf(ctx, edit, p.UpdatedAt); err != nil || !reflect.DeepEqual(p.SessionAgents, edit.SessionAgents) {
		t.Fatalf("UpdateProjectSettingsIf = %+v, %v; want %+v", p, err, *edit.SessionAgents)
	}
	for project, want := range map[string]store.AgentDefaultLevels{
		"gordon": {Project: store.AgentDefaults{Implementation: "claude-fable",
			SessionAgents: store.SessionAgents{Chat: "claude-opus"}}, Global: global},
		"vigie": {Global: global},
	} {
		if d, err := s.AgentDefaults(ctx, project); err != nil || d != want {
			t.Errorf("AgentDefaults(%s) = %+v, %v; want %+v", project, d, err, want)
		}
	}
}

// TestLinkedTaskTakesTheGlobalAgent: a pull request's project without a
// settings row reads the global implementation agent as its default;
// one with a row its own.
func TestLinkedTaskTakesTheGlobalAgent(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings()}); err != nil {
		t.Fatal(err)
	}
	setGlobalAgents(t, s, store.AgentDefaults{Implementation: "gpt-sol"})
	for project, want := range map[string]string{"gordon": "claude-fable", "vigie": "gpt-sol"} {
		if lt, err := s.LinkedTask(ctx, 0, project); err != nil || lt.DefaultAgent != want {
			t.Errorf("LinkedTask(%s) = %+v, %v; want default agent %s", project, lt, err, want)
		}
	}
}

// TestGrantReceiverAndWebEditAgentDefaults: the receiver's /v2/ edits
// and the web role's settings page both write the default agents.
func TestGrantReceiverAndWebEditAgentDefaults(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver, web := role(t, dbURL), role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver, Web: web}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings()}); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]string{"receiver": receiver, "web": web} {
		rs, err := store.Open(ctx, storetest.WithUser(t, dbURL, r, rolePassword))
		if err != nil {
			t.Fatal(err)
		}
		p := gordonEdit()
		p.SessionAgents = &store.SessionAgents{Chat: name}
		if got, err := rs.UpdateProjectSettings(ctx, p); err != nil || got.SessionAgents.Chat != name {
			t.Errorf("%s: UpdateProjectSettings = %+v, %v", name, got.SessionAgents, err)
		}
		g := store.GlobalSettings{AutoMerge: true, Agents: &store.AgentDefaults{Implementation: name}, UpdatedBy: settingsEditor}
		if got, err := rs.UpdateGlobalSettings(ctx, g); err != nil || got.Agents.Implementation != name {
			t.Errorf("%s: UpdateGlobalSettings = %+v, %v", name, got.Agents, err)
		}
		rs.Close()
	}
}
