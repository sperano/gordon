package profile

import "testing"

// sessionsProject has an ask Session on claude-sonnet and a fan-out one
// on gpt-sol.
func sessionsProject() Project {
	return Project{Name: "sillage", AskSession: &AskSession{Name: "ask", Variant: "claude-sonnet"},
		FanOutSessions: []AskSession{{Name: "ask-gpt", Variant: "gpt-sol"}}}
}

func TestSessionOf(t *testing.T) {
	p := sessionsProject()
	for agent, want := range map[string]string{"claude-sonnet": "ask", "gpt-sol": "ask-gpt", "deepseek": "", "": ""} {
		s, ok := p.SessionOf(agent)
		if ok != (want != "") || s.Name != want {
			t.Errorf("SessionOf(%q) = %q %v, want %q", agent, s.Name, ok, want)
		}
	}
	if _, ok := (Project{}).SessionOf("gpt-sol"); ok {
		t.Error("a project without Sessions has one")
	}
}

// TestAskSessionFor: the first level a Session runs picks it, a level
// none runs is skipped, and the ask Session answers without one.
func TestAskSessionFor(t *testing.T) {
	p := sessionsProject()
	for _, c := range []struct {
		name   string
		levels []string
		want   string
	}{
		{"no level", nil, "ask"},
		{"empty levels", []string{"", ""}, "ask"},
		{"first level", []string{"gpt-sol", "claude-sonnet"}, "ask-gpt"},
		{"first level skipped", []string{"deepseek", "gpt-sol"}, "ask-gpt"},
		{"no level runs", []string{"deepseek", "qwen-coder"}, "ask"},
	} {
		if got := p.AskSessionFor(c.levels...); got == nil || got.Name != c.want {
			t.Errorf("%s: %+v, want %s", c.name, got, c.want)
		}
	}
	if got := (Project{}).AskSessionFor("gpt-sol"); got != nil {
		t.Errorf("without an ask Session: %+v, want none", got)
	}
}

// TestDefaultAgentOf: the project's own agent, else a configured global
// one, else none.
func TestDefaultAgentOf(t *testing.T) {
	c := Defaults()
	agent := c.DefaultVariant
	for _, tc := range []struct {
		name, project, global, want string
	}{
		{"project", "gpt-sol", agent, "gpt-sol"},
		{"project not checked", "retired", agent, "retired"},
		{"global", "", agent, agent},
		{"global not configured", "", "retired", ""},
		{"neither", "", "", ""},
	} {
		if got := c.DefaultAgentOf(tc.project, tc.global); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
