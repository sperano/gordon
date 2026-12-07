package profile

import (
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
