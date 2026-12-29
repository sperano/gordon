package settings

import (
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// sessionsConfig is testConfig with gordon's ask Session on claude-opus
// and a fan-out one on claude-fable.
func sessionsConfig() profile.Config {
	cfg := testConfig()
	cfg.Projects[0].AskSession = &profile.AskSession{Name: "ask-gordon", Variant: "claude-opus"}
	cfg.Projects[0].FanOutSessions = []profile.AskSession{{Name: "ask-gordon-fable", Variant: "claude-fable"}}
	return cfg
}

// TestSeedsTakeTheGlobalAgent: a configured global implementation agent
// seeds every project, over its auto_assign_variant, with that agent's
// effort; one the configuration lacks is skipped.
func TestSeedsTakeTheGlobalAgent(t *testing.T) {
	for global, want := range map[string][]string{
		"deepseek": {"deepseek", "deepseek", "deepseek"},
		"retired":  {"claude-opus", "claude-fable", "deepseek"},
	} {
		var got, efforts []string
		for _, s := range Seeds(testConfig(), dispatch.Limits{}, global) {
			got, efforts = append(got, s.DefaultAgent), append(efforts, s.DefaultEffort)
		}
		if !slices.Equal(got, want) {
			t.Errorf("global %s: agents %v, want %v", global, got, want)
		}
		if global == "deepseek" && !slices.Equal(efforts, []string{"", "", ""}) {
			t.Errorf("global %s: efforts %q, want deepseek's own", global, efforts)
		}
	}
}

// TestValidateSessionAgents: a project's chat and planning agents must
// each be run by one of its ask Sessions, "" following the global one;
// no SessionAgents (a client that predates them) is not checked.
func TestValidateSessionAgents(t *testing.T) {
	cfg := sessionsConfig()
	for name, c := range map[string]struct {
		agents *store.SessionAgents
		want   string
	}{
		"none":            {nil, ""},
		"inherit":         {&store.SessionAgents{}, ""},
		"ask session":     {&store.SessionAgents{Chat: "claude-opus", Plan: "claude-opus"}, ""},
		"fan-out session": {&store.SessionAgents{Chat: "claude-fable"}, ""},
		"chat without a session": {&store.SessionAgents{Chat: "deepseek"},
			`invalid project settings: chat_agent "deepseek": no ask Session of gordon runs it (it runs ["claude-opus" "claude-fable"])`},
		"plan not configured": {&store.SessionAgents{Plan: "retired"},
			`invalid project settings: plan_agent "retired": no ask Session of gordon runs it (it runs ["claude-opus" "claude-fable"])`},
	} {
		t.Run(name, func(t *testing.T) {
			s := valid()
			s.SessionAgents = c.agents
			err := Validate(cfg, s)
			if c.want == "" && err != nil || c.want != "" && (err == nil || err.Error() != c.want || !errors.Is(err, ErrInvalid)) {
				t.Fatalf("Validate = %v, want %q", err, c.want)
			}
		})
	}
	s := valid()
	s.SessionAgents = &store.SessionAgents{Chat: "claude-opus"}
	want := `invalid project settings: chat_agent "claude-opus": no ask Session of gordon runs it (it runs [])`
	if err := Validate(testConfig(), s); err == nil || err.Error() != want {
		t.Fatalf("project without Sessions: Validate = %v, want %q", err, want)
	}
}

func TestSessionAgentNames(t *testing.T) {
	if got := SessionAgentNames(sessionsConfig().Projects[0]); !slices.Equal(got, []string{"claude-opus", "claude-fable"}) {
		t.Errorf("names %v, want the ask Session's then the fan-out one's", got)
	}
	if got := SessionAgentNames(profile.Project{}); got == nil || len(got) != 0 {
		t.Errorf("names %v, want an empty list", got)
	}
}

// TestValidateAgentDefaults: each global default agent must be a
// configured one, "" for none.
func TestValidateAgentDefaults(t *testing.T) {
	cfg := testConfig()
	for name, c := range map[string]struct {
		agents store.AgentDefaults
		want   string
	}{
		"none":  {store.AgentDefaults{}, ""},
		"every": {store.AgentDefaults{Implementation: "deepseek", SessionAgents: store.SessionAgents{Chat: "claude-opus", Plan: "claude-fable"}}, ""},
		"implementation": {store.AgentDefaults{Implementation: "retired"},
			`invalid global settings: default_agent "retired" is not a configured agent`},
		"chat": {store.AgentDefaults{SessionAgents: store.SessionAgents{Chat: "retired"}},
			`invalid global settings: chat_agent "retired" is not a configured agent`},
		"plan": {store.AgentDefaults{SessionAgents: store.SessionAgents{Plan: "retired"}},
			`invalid global settings: plan_agent "retired" is not a configured agent`},
	} {
		t.Run(name, func(t *testing.T) {
			err := ValidateAgentDefaults(cfg, c.agents)
			if c.want == "" && err != nil || c.want != "" && (err == nil || err.Error() != c.want || !errors.Is(err, ErrInvalidGlobal)) {
				t.Fatalf("ValidateAgentDefaults = %v, want %q", err, c.want)
			}
		})
	}
}
