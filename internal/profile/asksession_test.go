package profile

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func askConfig(a *AskSession) Config {
	c := Defaults()
	c.Projects[0].AskSession = a
	return c
}

func validAsk() *AskSession {
	return &AskSession{Name: "ask-hollingsworth", Variant: defaultVariant, TurnTimeoutSeconds: 600}
}

// TestValidateAskSessions: no session and a valid one pass.
func TestValidateAskSessions(t *testing.T) {
	for name, a := range map[string]*AskSession{"none": nil, "valid": validAsk(),
		"dotted name":     {Name: "ask.hollingsworth", Variant: defaultVariant},
		"largest timeout": {Name: "ask", Variant: defaultVariant, TurnTimeoutSeconds: MaxAskTurnTimeoutSeconds}} {
		if err := askConfig(a).ValidateAskSessions(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidateGlobalSession(t *testing.T) {
	c := Defaults()
	c.GlobalSession = &GlobalSession{AskSession: *validAsk()}
	if err := c.ValidateAskSessions(); err != nil {
		t.Fatal(err)
	}
	c.GlobalSession.Name = "Global"
	if err := c.ValidateAskSessions(); err == nil || !strings.Contains(err.Error(), "global_session name") {
		t.Fatalf("invalid global session = %v", err)
	}
}

func TestValidateAskSessionsRefusals(t *testing.T) {
	edit := func(f func(*AskSession)) *AskSession {
		a := validAsk()
		f(a)
		return a
	}
	cases := map[string]struct {
		a    *AskSession
		want string
	}{
		"empty name":       {edit(func(a *AskSession) { a.Name = "" }), `ask_session name "" is not a Kubernetes object name`},
		"upper-case name":  {edit(func(a *AskSession) { a.Name = "Ask" }), `ask_session name "Ask" is not`},
		"name with slash":  {edit(func(a *AskSession) { a.Name = "a/b" }), `ask_session name "a/b" is not`},
		"name too long":    {edit(func(a *AskSession) { a.Name = strings.Repeat("a", maxSessionName+1) }), "is not a Kubernetes object name"},
		"unknown variant":  {edit(func(a *AskSession) { a.Variant = "nobody" }), `ask_session variant "nobody" is not in variants`},
		"negative timeout": {edit(func(a *AskSession) { a.TurnTimeoutSeconds = -1 }), "turn_timeout_seconds -1 is negative"},
		"timeout overflows": {edit(func(a *AskSession) { a.TurnTimeoutSeconds = MaxAskTurnTimeoutSeconds + 1 }),
			"turn_timeout_seconds 9223372037 is over 9223372036"},
	}
	for name, c := range cases {
		err := askConfig(c.a).ValidateAskSessions()
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), "project hollingsworth: ") {
			t.Errorf("%s: %v, want project hollingsworth: ... %q", name, err, c.want)
		}
	}
}

func TestAskTurnTimeout(t *testing.T) {
	if got := (AskSession{}).TurnTimeout(); got != DefaultAskTurnTimeout {
		t.Errorf("default %s, want %s", got, DefaultAskTurnTimeout)
	}
	if got := (AskSession{TurnTimeoutSeconds: 90}).TurnTimeout(); got != 90*time.Second {
		t.Errorf("set %s, want 1m30s", got)
	}
	if got := (AskSession{TurnTimeoutSeconds: MaxAskTurnTimeoutSeconds}).TurnTimeout(); got != 9223372036*time.Second {
		t.Errorf("largest %s, want 9223372036s, not wrapped", got)
	}
}

// fanOutConfig is askConfig's valid session with further fan-out
// sessions.
func fanOutConfig(extra ...AskSession) Config {
	c := askConfig(validAsk())
	c.Projects[0].FanOutSessions = extra
	return c
}

// TestFanOutSessions pins the fan-out list: the ask session first, the
// further ones in order, none without an ask session; and a valid list,
// up to MaxFanOutSessions, passes.
func TestFanOutSessions(t *testing.T) {
	extra := []AskSession{{Name: "ask-gpt", Variant: "gpt-sol"}, {Name: "ask-deepseek", Variant: "deepseek"},
		{Name: "ask-qwen", Variant: "qwen-coder"}}
	c := fanOutConfig(extra...)
	if err := c.ValidateAskSessions(); err != nil {
		t.Fatal(err)
	}
	got := c.Projects[0].FanOut()
	if len(got) != MaxFanOutSessions || got[0].Name != "ask-hollingsworth" || got[1].Name != "ask-gpt" ||
		got[3].Name != "ask-qwen" {
		t.Errorf("FanOut = %+v", got)
	}
	if got := askConfig(validAsk()).Projects[0].FanOut(); len(got) != 1 {
		t.Errorf("FanOut without fan-out sessions = %+v, want the ask session alone", got)
	}
	if got := askConfig(nil).Projects[0].FanOut(); got != nil {
		t.Errorf("FanOut without an ask session = %+v, want none", got)
	}
}

func TestFanOutSessionsRefusals(t *testing.T) {
	gpt := AskSession{Name: "ask-gpt", Variant: "gpt-sol"}
	orphan := askConfig(nil)
	orphan.Projects[0].FanOutSessions = []AskSession{gpt}
	cases := map[string]struct {
		c    Config
		want string
	}{
		"without ask_session": {orphan, "fan_out_sessions without ask_session"},
		"too many": {fanOutConfig(gpt, AskSession{Name: "b", Variant: "deepseek"}, AskSession{Name: "c", Variant: "qwen-coder"},
			AskSession{Name: "d", Variant: "gpt-astra"}), "5 ask sessions, at most 4"},
		"same session":   {fanOutConfig(AskSession{Name: "ask-hollingsworth", Variant: "gpt-sol"}), "fan_out_sessions[0] repeats"},
		"same variant":   {fanOutConfig(gpt, AskSession{Name: "ask-gpt2", Variant: "gpt-sol"}), "fan_out_sessions[1] repeats"},
		"bad name":       {fanOutConfig(AskSession{Name: "A", Variant: "gpt-sol"}), `fan_out_sessions[0] name "A" is not`},
		"unknown agent":  {fanOutConfig(AskSession{Name: "x", Variant: "nobody"}), `fan_out_sessions[0] variant "nobody"`},
		"negative limit": {fanOutConfig(AskSession{Name: "x", Variant: "gpt-sol", TurnTimeoutSeconds: -1}), "is negative"},
	}
	for name, c := range cases {
		err := c.c.ValidateAskSessions()
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), "project hollingsworth: ") {
			t.Errorf("%s: %v, want project hollingsworth: ... %q", name, err, c.want)
		}
	}
}

// TestOnDemandDecodes: on_demand is read from the routing file (whose
// loader refuses an unknown field) and passes validation.
func TestOnDemandDecodes(t *testing.T) {
	var a AskSession
	dec := json.NewDecoder(strings.NewReader(`{"name":"session-puckdb","variant":"claude-opus","on_demand":true}`))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil || !a.OnDemand {
		t.Fatalf("decoded %+v, %v, want on_demand", a, err)
	}
	a.Variant = defaultVariant
	if err := askConfig(&a).ValidateAskSessions(); err != nil {
		t.Errorf("on-demand session refused: %v", err)
	}
}

// TestOnDemandSessions: the projects' on-demand ask and fan-out
// Sessions are named, a warm one is not, and none is nil.
func TestOnDemandSessions(t *testing.T) {
	if got := askConfig(validAsk()).OnDemandSessions(); got != nil {
		t.Errorf("warm sessions only: %v, want nil", got)
	}
	if got := askConfig(nil).OnDemandSessions(); got != nil {
		t.Errorf("no session: %v, want nil", got)
	}
	ask := validAsk()
	ask.OnDemand = true
	c := askConfig(ask)
	c.Projects[0].FanOutSessions = []AskSession{{Name: "ask-gpt", Variant: "gpt-sol"},
		{Name: "ask-qwen", Variant: "qwen-coder", OnDemand: true}}
	want := map[string]bool{"ask-hollingsworth": true, "ask-qwen": true}
	if got := c.OnDemandSessions(); !reflect.DeepEqual(got, want) {
		t.Errorf("OnDemandSessions = %v, want %v", got, want)
	}
}
