package mcp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestMintAskIsTheHMACOfTheTask(t *testing.T) {
	h := hmac.New(sha256.New, testKey)
	h.Write([]byte("gordon-mcp/v2/ask/2080"))
	want := "gmcp1_ask-2080_" + base64.RawURLEncoding.EncodeToString(h.Sum(nil))
	if got := keyring(t).MintAsk(2080); got != want {
		t.Fatalf("MintAsk = %q, want %q", got, want)
	}
}

// TestAuthenticateNamesTheAskedTask: an ask token authenticates its
// task's reads, and Verify (the session store, the message route)
// refuses it.
func TestAuthenticateNamesTheAskedTask(t *testing.T) {
	k := keyring(t)
	token := k.MintAsk(2080)
	if p, err := k.Authenticate(token); err != nil || p != (Principal{Task: 2080, Ask: true}) {
		t.Errorf("Authenticate = %+v, %v", p, err)
	}
	if task, err := k.Verify(token); !errors.Is(err, errBadToken) || task != 0 {
		t.Errorf("Verify = %d, %v; want errBadToken", task, err)
	}
}

// TestAuthenticateRefusesForgedAskTokens: neither kind of token passes
// for the other, nor for another task, key or malformed id.
func TestAuthenticateRefusesForgedAskTokens(t *testing.T) {
	k := keyring(t)
	other, err := NewKeyring([]byte(strings.Repeat("o", MinKeyBytes)))
	if err != nil {
		t.Fatal(err)
	}
	askMAC := strings.SplitN(k.MintAsk(2080), "_", 3)[2]
	taskMAC := strings.SplitN(k.Mint(2080), "_", 3)[2]
	triage, _ := k.MintIdentity(IdentityClusterTriage)
	identityMAC := strings.SplitN(triage, "_", 3)[2]
	for name, token := range map[string]string{
		"other key":           other.MintAsk(2080),
		"other task":          "gmcp1_ask-2081_" + askMAC,
		"task MAC as ask":     "gmcp1_ask-2080_" + taskMAC,
		"ask MAC as task":     "gmcp1_2080_" + askMAC,
		"identity MAC as ask": "gmcp1_ask-2080_" + identityMAC,
		"no task":             "gmcp1_ask-_" + askMAC,
		"zero task":           "gmcp1_ask-0_" + askMAC,
		"padded task":         "gmcp1_ask-02080_" + askMAC,
		"truncated MAC":       "gmcp1_ask-2080_" + askMAC[:10],
	} {
		if p, err := k.Authenticate(token); !errors.Is(err, errBadToken) || p != (Principal{}) {
			t.Errorf("%s: Authenticate = %+v, %v; want errBadToken", name, p, err)
		}
	}
}

// askHookToken is the token the hollingsworth ask hook takes from an
// ask's message: an agent-bound token must still match it.
var askHookToken = regexp.MustCompile(`^gmcp1_ask-(\d+)_[A-Za-z0-9_-]+$`)

// TestMintAskAsNamesItsAgent: the agent in base64url, then the HMAC of
// the task and the agent; it authenticates as the ask of that agent,
// matches the ask hook's pattern, and is no task token.
func TestMintAskAsNamesItsAgent(t *testing.T) {
	k := keyring(t)
	token, err := k.MintAskAs(2080, "claude-opus")
	if err != nil {
		t.Fatal(err)
	}
	h := hmac.New(sha256.New, testKey)
	h.Write([]byte("gordon-mcp/v2/ask-agent/2080/claude-opus"))
	want := "gmcp1_ask-2080_Y2xhdWRlLW9wdXM_" + base64.RawURLEncoding.EncodeToString(h.Sum(nil))
	if token != want {
		t.Fatalf("MintAskAs = %q, want %q", token, want)
	}
	if m := askHookToken.FindStringSubmatch(token); m == nil || m[1] != "2080" {
		t.Errorf("ask hook pattern does not take %q", token)
	}
	if p, err := k.Authenticate(token); err != nil || p != (Principal{Task: 2080, Ask: true, Agent: "claude-opus"}) {
		t.Errorf("Authenticate = %+v, %v", p, err)
	}
	if task, err := k.Verify(token); !errors.Is(err, errBadToken) || task != 0 {
		t.Errorf("Verify = %d, %v; want errBadToken", task, err)
	}
}

// TestMintAskAsRefusesNoAgentName: an empty agent, one with a character
// an agent name never holds, or one too long, gets no token.
func TestMintAskAsRefusesNoAgentName(t *testing.T) {
	for _, agent := range []string{"", "claude opus", "a/b", strings.Repeat("a", 65)} {
		if token, err := keyring(t).MintAskAs(2080, agent); err == nil || token != "" {
			t.Errorf("MintAskAs(%q) = %q, %v; want an error", agent, token, err)
		}
	}
}

// TestAuthenticateRefusesForgedAgentAskTokens: the agent is under the
// MAC, so neither another agent, another task, an agentless ask's MAC,
// nor a malformed agent part passes.
func TestAuthenticateRefusesForgedAgentAskTokens(t *testing.T) {
	k := keyring(t)
	token, err := k.MintAskAs(2080, "claude-opus")
	if err != nil {
		t.Fatal(err)
	}
	mac := token[len(token)-macLength:]
	agentless := strings.SplitN(k.MintAsk(2080), "_", 3)[2]
	enc := base64.RawURLEncoding.EncodeToString
	for name, forged := range map[string]string{
		"other agent":         "gmcp1_ask-2080_" + enc([]byte("codex")) + "_" + mac,
		"other task":          "gmcp1_ask-2081_" + enc([]byte("claude-opus")) + "_" + mac,
		"agentless MAC":       "gmcp1_ask-2080_" + enc([]byte("claude-opus")) + "_" + agentless,
		"garbled agent":       "gmcp1_ask-2080_" + mac[:macLength-1] + "x" + "_" + mac,
		"agent no name":       "gmcp1_ask-2080_" + enc([]byte("a b")) + "_" + mac,
		"agent not base64url": "gmcp1_ask-2080_Y2xh!WRl_" + mac,
		"agent non-canonical": "gmcp1_ask-2080_Y2xhdWRlLW9wdXN_" + mac,
		"no separator":        "gmcp1_ask-2080_Y2xhdWRlLW9wdXMx" + mac,
		"empty agent":         "gmcp1_ask-2080__" + mac,
		"padded task":         "gmcp1_ask-02080_" + enc([]byte("claude-opus")) + "_" + mac,
		"not an ask":          "gmcp1_2080_" + enc([]byte("claude-opus")) + "_" + mac,
	} {
		if p, err := k.Authenticate(forged); !errors.Is(err, errBadToken) || p != (Principal{}) {
			t.Errorf("%s: Authenticate = %+v, %v; want errBadToken", name, p, err)
		}
	}
}

// TestAuthenticateRefusesVersion1AskTokens: ask tokens minted under the
// version 1 contexts, which named a task by its key, are refused, with or
// without their agent.
func TestAuthenticateRefusesVersion1AskTokens(t *testing.T) {
	mac := func(msg string) string {
		h := hmac.New(sha256.New, testKey)
		h.Write([]byte(msg))
		return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
	}
	agent := base64.RawURLEncoding.EncodeToString([]byte("claude-opus"))
	for _, token := range []string{
		"gmcp1_ask-2080_" + mac("gordon-mcp/v1/ask/2080"),
		"gmcp1_ask-2080_" + agent + "_" + mac("gordon-mcp/v1/ask-agent/2080/claude-opus"),
	} {
		if p, err := keyring(t).Authenticate(token); !errors.Is(err, errBadToken) || p != (Principal{}) {
			t.Errorf("Authenticate(%q) = %+v, %v; want errBadToken", token, p, err)
		}
	}
}

func TestVerifyAskReturnsTheAskTokensTask(t *testing.T) {
	k := keyring(t)
	as, err := k.MintAskAs(2080, "claude-opus")
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{k.MintAsk(2080), as} {
		if task, err := k.VerifyAsk(token); err != nil || task != 2080 {
			t.Errorf("VerifyAsk(%q) = %d, %v; want 2080", token, task, err)
		}
	}
}

func TestVerifyAskRefusesEveryOtherToken(t *testing.T) {
	k := keyring(t)
	identity, err := k.MintIdentity(IdentityGlobalChat)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{k.Mint(2080), identity, k.MintAsk(2080) + "x", ""} {
		if task, err := k.VerifyAsk(token); !errors.Is(err, errBadToken) || task != 0 {
			t.Errorf("VerifyAsk(%q) = %d, %v; want errBadToken", token, task, err)
		}
	}
}
