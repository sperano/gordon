package profile

import (
	"encoding/json"
	"strings"
	"testing"
)

func claudeTemplate() SessionTemplate {
	return SessionTemplate{Name: "claude", Variant: defaultVariant,
		Spec: json.RawMessage(`{"worker":{"type":"claude-code"}}`), RefreshCommand: []string{"refresh"}}
}

func codexTemplate() SessionTemplate {
	return SessionTemplate{Name: "codex", Variant: "gpt-sol", Spec: json.RawMessage(`{"worker":{"type":"codex"}}`)}
}

func managedGlobal() *GlobalSession {
	return &GlobalSession{AskSession: AskSession{Name: "global-chat"},
		Templates: []SessionTemplate{claudeTemplate(), codexTemplate()}}
}

// TestGlobalSessionReadsBothShapes: the old single-session shape still
// loads, unmanaged; the templates' shape loads managed.
func TestGlobalSessionReadsBothShapes(t *testing.T) {
	var old Config
	if err := json.Unmarshal([]byte(`{"global_session":{"name":"global-chat","variant":"claude-opus",`+
		`"turn_timeout_seconds":90}}`), &old); err != nil {
		t.Fatal(err)
	}
	if g := old.GlobalSession; g.Name != "global-chat" || g.Variant != defaultVariant || g.TurnTimeoutSeconds != 90 ||
		g.Managed() {
		t.Fatalf("old shape = %+v", g)
	}
	var cfg Config
	if err := json.Unmarshal([]byte(`{"global_session":{"name":"global-chat","templates":[`+
		`{"name":"codex","variant":"gpt-sol","spec":{"worker":{"type":"codex"}},"refresh_command":["a","b"]}]}}`),
		&cfg); err != nil {
		t.Fatal(err)
	}
	g := cfg.GlobalSession
	if !g.Managed() || g.Templates[0].Name != "codex" || string(g.Templates[0].Spec) != `{"worker":{"type":"codex"}}` ||
		strings.Join(g.Templates[0].RefreshCommand, " ") != "a b" {
		t.Fatalf("templates shape = %+v", g)
	}
}

func TestGlobalSessionChosenAndDefaults(t *testing.T) {
	g := managedGlobal()
	if got := g.Chosen("codex").Name; got != "codex" {
		t.Errorf("Chosen(codex) = %s", got)
	}
	if got := g.Chosen("").Name; got != "claude" {
		t.Errorf("Chosen(\"\") = %s, want the first", got)
	}
	if got := g.Chosen("gone").Name; got != "claude" {
		t.Errorf("Chosen(gone) = %s, want the first", got)
	}
	if got := g.DefaultVariant(); got != defaultVariant {
		t.Errorf("managed DefaultVariant = %s", got)
	}
	g.Variant = "gpt-sol"
	if got := g.DefaultVariant(); got != "gpt-sol" {
		t.Errorf("DefaultVariant with a variant = %s", got)
	}
	if got := (GlobalSession{AskSession: AskSession{Variant: "x"}}).DefaultVariant(); got != "x" {
		t.Errorf("unmanaged DefaultVariant = %s", got)
	}
	if got := g.WorkspaceClaim(); got != "workspace-global-chat-0" {
		t.Errorf("WorkspaceClaim = %s", got)
	}
}

func TestValidateManagedGlobalSession(t *testing.T) {
	c := Defaults()
	c.GlobalSession = managedGlobal()
	if err := c.ValidateAskSessions(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateManagedGlobalSessionRefusals(t *testing.T) {
	edit := func(f func(*GlobalSession)) *GlobalSession {
		g := managedGlobal()
		f(g)
		return g
	}
	cases := map[string]struct {
		g    *GlobalSession
		want string
	}{
		"long name": {edit(func(g *GlobalSession) { g.Name = strings.Repeat("a", MaxManagedSessionName+1) }),
			"is over 52 characters"},
		"bad variant": {edit(func(g *GlobalSession) { g.Variant = "nobody" }), `variant "nobody" is not in variants`},
		"on demand": {edit(func(g *GlobalSession) { g.OnDemand = true }),
			"on_demand is for a project's sessions: use templates"},
		"bad template": {edit(func(g *GlobalSession) { g.Templates[0].Name = "Claude" }), `templates[0] name "Claude" is not a DNS label`},
		"repeated": {edit(func(g *GlobalSession) {
			g.Templates[1].Name = "claude"
			g.Templates[1].Spec = g.Templates[0].Spec
			g.Templates[1].Variant = defaultVariant
		}),
			`templates[1] repeats name "claude"`},
		"template variant": {edit(func(g *GlobalSession) { g.Templates[1].Variant = "nobody" }),
			`templates[1] codex: variant "nobody" is not in variants`},
		"reserved label": {edit(func(g *GlobalSession) { g.Templates[0].Labels = map[string]string{ReservedPrefix + "x": "y"} }),
			"claude: it sets gordon.spe.quebec/x, which Gordon owns"},
		"reserved annotation": {edit(func(g *GlobalSession) {
			g.Templates[0].Annotations = map[string]string{ReservedPrefix + "a": "y"}
		}), "claude: it sets gordon.spe.quebec/a, which Gordon owns"},
		"empty refresh": {edit(func(g *GlobalSession) { g.Templates[0].RefreshCommand = []string{"", "x"} }),
			"claude: refresh_command starts with an empty program"},
		"spec not object": {edit(func(g *GlobalSession) { g.Templates[0].Spec = json.RawMessage(`[]`) }),
			"claude: spec is not a JSON object"},
		"no spec": {edit(func(g *GlobalSession) { g.Templates[0].Spec = nil }), "claude: spec is not a JSON object"},
		"no worker": {edit(func(g *GlobalSession) { g.Templates[0].Spec = json.RawMessage(`{}`) }),
			"claude: spec has no worker object"},
		"worker not object": {edit(func(g *GlobalSession) { g.Templates[0].Spec = json.RawMessage(`{"worker":"x"}`) }),
			"claude: spec has no worker object"},
		"wrong runner": {edit(func(g *GlobalSession) { g.Templates[1].Spec = json.RawMessage(`{"worker":{"type":"claude-code"}}`) }),
			`codex: spec.worker.type "claude-code" is not the variant's runner type "codex"`},
	}
	for name, tc := range cases {
		c := Defaults()
		c.GlobalSession = tc.g
		err := c.ValidateAskSessions()
		if err == nil || !strings.Contains(err.Error(), "global_session ") || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

// TestGlobalSessionTemplateUnknownRunner: a template whose variant's
// runner is not configured is refused, even with a spec whose worker
// type is the missing runner's empty one.
func TestGlobalSessionTemplateUnknownRunner(t *testing.T) {
	c := Defaults()
	g := managedGlobal()
	v := c.Variants[g.Templates[1].Variant]
	v.Runner = "nobody"
	c.Variants["orphan"] = v
	g.Templates[1].Variant = "orphan"
	g.Templates[1].Spec = json.RawMessage(`{"worker":{}}`)
	c.GlobalSession = g
	err := c.ValidateAskSessions()
	const want = `global_session templates[1] codex: variant "orphan"'s runner "nobody" is not in runners`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want %q", err, want)
	}
}
