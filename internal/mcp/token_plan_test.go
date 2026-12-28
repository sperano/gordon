package mcp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestMintPlanNamesItsAgentAndRequest: the agent and the request in
// base64url, then the HMAC of the task, the agent and the request under
// the planning context; it matches the ask hook's pattern and
// authenticates as that request's planning, an ask of its agent.
func TestMintPlanNamesItsAgentAndRequest(t *testing.T) {
	k := keyring(t)
	token, err := k.MintPlan(2080, "claude-opus", "web-r1")
	if err != nil {
		t.Fatal(err)
	}
	h := hmac.New(sha256.New, testKey)
	h.Write([]byte("gordon-mcp/v2/plan/2080/claude-opus/web-r1"))
	enc := base64.RawURLEncoding.EncodeToString
	if want := "gmcp1_ask-2080_" + enc([]byte("claude-opus/web-r1")) + "_" + enc(h.Sum(nil)); token != want {
		t.Fatalf("MintPlan = %q, want %q", token, want)
	}
	if m := askHookToken.FindStringSubmatch(token); m == nil || m[1] != "2080" {
		t.Errorf("ask hook pattern does not take %q", token)
	}
	want := Principal{Task: 2080, Ask: true, Agent: "claude-opus", Plan: "web-r1"}
	if p, err := k.Authenticate(token); err != nil || p != want {
		t.Errorf("Authenticate = %+v, %v; want %+v", p, err, want)
	}
	if task, err := k.VerifyAsk(token); err != nil || task != 2080 {
		t.Errorf("VerifyAsk = %d, %v; want the ask conversation's task", task, err)
	}
	if task, err := k.Verify(token); !errors.Is(err, errBadToken) || task != 0 {
		t.Errorf("Verify = %d, %v; want errBadToken", task, err)
	}
}

// TestMintPlanRefusesBadArguments: no agent name, or no command key,
// gets no token.
func TestMintPlanRefusesBadArguments(t *testing.T) {
	for _, c := range []struct{ agent, request string }{
		{"", "web-r1"}, {"claude opus", "web-r1"}, {"claude-opus", ""}, {"claude-opus", "a/b"},
		{"claude-opus", strings.Repeat("k", event.MaxCommandKeyLength+1)},
	} {
		if token, err := keyring(t).MintPlan(2080, c.agent, c.request); err == nil || token != "" {
			t.Errorf("MintPlan(%q, %q) = %q, %v; want an error", c.agent, c.request, token, err)
		}
	}
}

// TestAuthenticateRefusesForgedPlanTokens: the request is under the MAC,
// so neither another request, agent or task passes, an ask token's MAC
// never makes a planning token, nor a planning token's MAC an ask token
// with all of an ask's writes.
func TestAuthenticateRefusesForgedPlanTokens(t *testing.T) {
	k := keyring(t)
	token, err := k.MintPlan(2080, "claude-opus", "web-r1")
	if err != nil {
		t.Fatal(err)
	}
	ask, err := k.MintAskAs(2080, "claude-opus")
	if err != nil {
		t.Fatal(err)
	}
	mac, askMAC := token[len(token)-macLength:], ask[len(ask)-macLength:]
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for name, forged := range map[string]string{
		"other request":           "gmcp1_ask-2080_" + enc("claude-opus/web-r2") + "_" + mac,
		"other agent":             "gmcp1_ask-2080_" + enc("codex/web-r1") + "_" + mac,
		"other task":              "gmcp1_ask-2081_" + enc("claude-opus/web-r1") + "_" + mac,
		"ask MAC as planning":     "gmcp1_ask-2080_" + enc("claude-opus/web-r1") + "_" + askMAC,
		"planning MAC as ask":     "gmcp1_ask-2080_" + enc("claude-opus") + "_" + mac,
		"empty request":           "gmcp1_ask-2080_" + enc("claude-opus/") + "_" + mac,
		"request not a key":       "gmcp1_ask-2080_" + enc("claude-opus/a b") + "_" + mac,
		"agent no name":           "gmcp1_ask-2080_" + enc("a b/web-r1") + "_" + mac,
		"planning MAC as a task":  "gmcp1_2080_" + enc("claude-opus/web-r1") + "_" + mac,
		"second slash in request": "gmcp1_ask-2080_" + enc("claude-opus/web/r1") + "_" + mac,
	} {
		if p, err := k.Authenticate(forged); !errors.Is(err, errBadToken) || p != (Principal{}) {
			t.Errorf("%s: Authenticate = %+v, %v; want errBadToken", name, p, err)
		}
	}
}
