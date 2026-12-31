package graph_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// sessionsRouting is testRouting with gordon's fan-out Session on
// gpt-sol beside its ask Session on claude-fable.
func sessionsRouting() profile.Config {
	c := testRouting()
	c.Projects[0].FanOutSessions = []profile.AskSession{{Name: "ask-gordon-gpt", Variant: "gpt-sol"}}
	return c
}

// sessionsResolver serves s with sessionsRouting, as the owner eric.
func sessionsResolver(s graph.Store) *graph.Resolver {
	return &graph.Resolver{Store: s, Routing: sessionsRouting(), Owner: "eric"}
}

const agentsQuery = `{ globalSettings { agentDefaults { implementation chat plan } agents defaultVariant } }`

// TestGlobalAgentDefaults: the global settings answer the default agents
// (none on the seeded row), every configured agent by name, and the
// routing configuration's default_variant (the fixture's claude-opus).
func TestGlobalAgentDefaults(t *testing.T) {
	wantData(t, run(t, &graphtest.Store{}, agentsQuery), `{"globalSettings":{"agentDefaults":{"implementation":null,
		"chat":null,"plan":null},"agents":["claude-fable","claude-haiku","claude-opus","claude-sonnet","deepseek",
		"gpt-astra","gpt-sol","qwen-coder"],"defaultVariant":"claude-opus"}}`)
}

// TestUpdateGlobalAgentDefaults: an edit with agentDefaults stores them,
// one without keeps the stored ones, and an agent the configuration
// lacks is refused with nothing written.
func TestUpdateGlobalAgentDefaults(t *testing.T) {
	s := editStore()
	const fields = `{ agentDefaults { implementation chat plan } }`
	wantData(t, asOwner(t, s, `mutation { updateGlobalSettings(settings: {autoMerge: true,
		agentDefaults: {implementation: "gpt-sol", chat: "claude-fable"}}) `+fields+` }`),
		`{"updateGlobalSettings":{"agentDefaults":{"implementation":"gpt-sol","chat":"claude-fable","plan":null}}}`)
	want := store.AgentDefaults{Implementation: "gpt-sol", SessionAgents: store.SessionAgents{Chat: "claude-fable"}}
	if got := s.GlobalSettingsRow.Agents; got == nil || *got != want {
		t.Fatalf("stored %+v, want %+v", got, want)
	}
	wantData(t, asOwner(t, s, `mutation { updateGlobalSettings(settings: {autoMerge: false}) `+fields+` }`),
		`{"updateGlobalSettings":{"agentDefaults":{"implementation":"gpt-sol","chat":"claude-fable","plan":null}}}`)
	wantError(t, asOwner(t, s, `mutation { updateGlobalSettings(settings: {autoMerge: true,
		agentDefaults: {plan: "retired"}}) `+fields+` }`),
		`invalid global settings: plan_agent "retired" is not a configured agent`, `null`)
	if got := s.GlobalSettingsRow; got.AutoMerge || *got.Agents != want {
		t.Fatalf("a refused edit wrote %+v", got)
	}
}

const sessionsQuery = `{ projectSettings(project: "gordon") { settings { sessionAgents { chat plan } }
	sessions { session agent } chatSession { session agent } planSession { session agent } } }`

// TestProjectSettingsSessions: the page lists the project's Sessions and
// the ones answering now, as the router picks them: the project's agent
// over the global one, a level no Session runs skipped for the next, the
// ask Session without either.
func TestProjectSettingsSessions(t *testing.T) {
	for _, c := range []struct {
		name           string
		project        store.SessionAgents
		global         store.SessionAgents
		projectJSON    string
		chat, planning string
	}{
		{"none", store.SessionAgents{}, store.SessionAgents{}, `{"chat":null,"plan":null}`, "ask-gordon", "ask-gordon"},
		{"global", store.SessionAgents{}, store.SessionAgents{Chat: "gpt-sol"}, `{"chat":null,"plan":null}`,
			"ask-gordon-gpt", "ask-gordon"},
		{"project over global", store.SessionAgents{Chat: "claude-fable", Plan: "gpt-sol"},
			store.SessionAgents{Chat: "gpt-sol", Plan: "claude-fable"}, `{"chat":"claude-fable","plan":"gpt-sol"}`,
			"ask-gordon", "ask-gordon-gpt"},
		{"global without a Session", store.SessionAgents{}, store.SessionAgents{Plan: "deepseek"},
			`{"chat":null,"plan":null}`, "ask-gordon", "ask-gordon"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := editStore()
			row := s.Settings["gordon"]
			row.SessionAgents = &c.project
			s.Settings["gordon"] = row
			s.GlobalSettingsRow = &store.GlobalSettings{Agents: &store.AgentDefaults{SessionAgents: c.global}}
			agentOf := map[string]string{"ask-gordon": "claude-fable", "ask-gordon-gpt": "gpt-sol"}
			wantData(t, runResolver(t, sessionsResolver(s), sessionsQuery), `{"projectSettings":{"settings":{
				"sessionAgents":`+c.projectJSON+`},"sessions":[{"session":"ask-gordon","agent":"claude-fable"},
				{"session":"ask-gordon-gpt","agent":"gpt-sol"}],
				"chatSession":{"session":"`+c.chat+`","agent":"`+agentOf[c.chat]+`"},
				"planSession":{"session":"`+c.planning+`","agent":"`+agentOf[c.planning]+`"}}}`)
		})
	}
}

// TestProjectSettingsSessionsWithoutALane: a project without an ask
// Session lists none and reads no agent settings; a failed agent read
// fails the page.
func TestProjectSettingsSessionsWithoutALane(t *testing.T) {
	s := editStore()
	wantData(t, run(t, s, `{ projectSettings(project: "wiki") { sessions { session } chatSession { session }
		planSession { session } } }`), `{"projectSettings":{"sessions":[],"chatSession":null,"planSession":null}}`)
	if n := s.Reads["AgentDefaults"]; n != 0 {
		t.Fatalf("agent settings read %d times, want none", n)
	}
	s.Fail = map[string]error{"AgentDefaults": errors.New("down")}
	wantError(t, run(t, s, `{ projectSettings(project: "gordon") { project } }`), "down", `{"projectSettings":null}`)
}

const editSessions = `mutation { updateProjectSettings(project: "gordon", settings: {defaultAgent: "gpt-sol",
	defaultMode: ASK, reviewers: [], concurrencySlots: 0, fixSuggestions: true`

// TestUpdateProjectSessionAgents: an edit with sessionAgents stores them
// (null follows the global setting), one without keeps the stored ones,
// and an agent none of the project's Sessions runs is refused with
// nothing written.
func TestUpdateProjectSessionAgents(t *testing.T) {
	s := editStore()
	r := sessionsResolver(s)
	const fields = `) { sessionAgents { chat plan } } }`
	wantData(t, runResolver(t, r, editSessions+`, sessionAgents: {chat: "gpt-sol"}}`+fields),
		`{"updateProjectSettings":{"sessionAgents":{"chat":"gpt-sol","plan":null}}}`)
	want := store.SessionAgents{Chat: "gpt-sol"}
	if got := s.Settings["gordon"].SessionAgents; got == nil || *got != want {
		t.Fatalf("stored %+v, want %+v", got, want)
	}
	wantData(t, runResolver(t, r, editSessions+`}`+fields),
		`{"updateProjectSettings":{"sessionAgents":{"chat":"gpt-sol","plan":null}}}`)
	wantError(t, runResolver(t, r, editSessions+`, sessionAgents: {plan: "deepseek"}}`+fields),
		`invalid project settings: plan_agent "deepseek": no ask Session of gordon runs it (it runs ["claude-fable" "gpt-sol"])`,
		`null`)
	if got := s.Settings["gordon"].SessionAgents; !reflect.DeepEqual(*got, want) {
		t.Fatalf("a refused edit wrote %+v", got)
	}
}

// TestOpenProjectChatNamesTheChatSession: the project chat names the
// Session its chat agent setting picks.
func TestOpenProjectChatNamesTheChatSession(t *testing.T) {
	s := &graphtest.Store{GlobalSettingsRow: &store.GlobalSettings{Agents: &store.AgentDefaults{
		SessionAgents: store.SessionAgents{Chat: "gpt-sol"}}}}
	wantData(t, runResolver(t, sessionsResolver(s), openGordonChat),
		`{"openProjectChat":{"id":"1","project":"gordon","session":"ask-gordon-gpt","variant":"gpt-sol"}}`)
	s.Fail = map[string]error{"AgentDefaults": errors.New("down")}
	wantError(t, runResolver(t, sessionsResolver(s), openGordonChat), "down", `null`)
}

// TestNewTaskOptionsTakeTheGlobalAgent: a project without settings
// offers the global implementation agent as a new task's default, over
// its auto_assign_variant (gordon's) or default_variant (wiki's, both
// claude-opus); one the configuration lacks is skipped.
func TestNewTaskOptionsTakeTheGlobalAgent(t *testing.T) {
	for global, want := range map[string]string{"gpt-sol": "gpt-sol", "retired": "claude-opus"} {
		s := &graphtest.Store{GlobalSettingsRow: &store.GlobalSettings{Agents: &store.AgentDefaults{
			Implementation: global}}}
		a := run(t, s, `{ newTaskOptions { project defaultAgent } }`)
		wantData(t, a, `{"newTaskOptions":[{"project":"gordon","defaultAgent":"`+want+`"},
			{"project":"wiki","defaultAgent":"`+want+`"}]}`)
	}
}

// TestNewTaskOptionsKeepTheProjectAgent: a project's own default agent
// (gordon's settings row, gpt-sol) beats the global implementation
// agent, which only a project without a row (wiki) takes.
func TestNewTaskOptionsKeepTheProjectAgent(t *testing.T) {
	s := settingsStore()
	s.GlobalSettingsRow = &store.GlobalSettings{Agents: &store.AgentDefaults{Implementation: "claude-haiku"}}
	wantData(t, run(t, s, `{ newTaskOptions { project defaultAgent } }`),
		`{"newTaskOptions":[{"project":"gordon","defaultAgent":"gpt-sol"},
			{"project":"wiki","defaultAgent":"claude-haiku"}]}`)
}

// TestNewTaskOptionsFailOnTheAgentDefaults: a failed read of the global
// implementation agent, for a project without a settings row, fails the
// options rather than offering no default agent.
func TestNewTaskOptionsFailOnTheAgentDefaults(t *testing.T) {
	s := commandStore()
	s.Fail = map[string]error{"AgentDefaults": errors.New("down")}
	wantError(t, run(t, s, `{ newTaskOptions { project defaultAgent } }`), "down", `null`)
}

// TestAgentEditsReplaceEveryField: a sessionAgents or agentDefaults
// edit replaces each of its fields, as a resourceDefaults edit does: a
// field it leaves out is null, so it clears the stored one.
func TestAgentEditsReplaceEveryField(t *testing.T) {
	s := editStore()
	row := s.Settings["gordon"]
	row.SessionAgents = &store.SessionAgents{Chat: "gpt-sol", Plan: "claude-fable"}
	s.Settings["gordon"] = row
	s.GlobalSettingsRow = &store.GlobalSettings{Agents: &store.AgentDefaults{Implementation: "gpt-sol",
		SessionAgents: store.SessionAgents{Chat: "gpt-sol", Plan: "claude-fable"}}}
	wantData(t, runResolver(t, sessionsResolver(s), editSessions+`, sessionAgents: {plan: "gpt-sol"}}) {
		sessionAgents { chat plan } } }`), `{"updateProjectSettings":{"sessionAgents":{"chat":null,"plan":"gpt-sol"}}}`)
	wantData(t, asOwner(t, s, `mutation { updateGlobalSettings(settings: {autoMerge: true,
		agentDefaults: {chat: "claude-fable"}}) { agentDefaults { implementation chat plan } } }`),
		`{"updateGlobalSettings":{"agentDefaults":{"implementation":null,"chat":"claude-fable","plan":null}}}`)
}

// TestGlobalDefaultVariant: defaultVariant is the routing
// configuration's default_variant, whatever it names.
func TestGlobalDefaultVariant(t *testing.T) {
	c := testRouting()
	c.DefaultVariant = "gpt-sol"
	r := &graph.Resolver{Store: &graphtest.Store{}, Routing: c, Owner: "eric"}
	wantData(t, runResolver(t, r, `{ globalSettings { defaultVariant } }`),
		`{"globalSettings":{"defaultVariant":"gpt-sol"}}`)
}
