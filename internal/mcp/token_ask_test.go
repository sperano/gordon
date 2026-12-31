package mcp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"regexp"
	"testing"
)

// askHookToken is the token the hollingsworth ask hook takes: every ask
// and planning token must still match it.
var askHookToken = regexp.MustCompile(`^gmcp1_ask-(\d+)_[A-Za-z0-9_-]+$`)

// legacyMAC is the base64url HMAC of msg under testKey, as Gordon signed
// the deterministic ask tokens it no longer mints.
func legacyMAC(msg string) string {
	h := hmac.New(sha256.New, testKey)
	h.Write([]byte(msg))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// legacyAskOf is the deterministic ask token Gordon minted for task id
// before an ask's token was tied to its ask (the former MintAsk).
func legacyAskOf(id string) string {
	return "gmcp1_ask-" + id + "_" + legacyMAC("gordon-mcp/v2/ask/"+id)
}

// legacyPlanOf is the version 2 planning token Gordon minted for task
// id's claude-opus Session's planning request web-r1, which the
// request's message carried.
func legacyPlanOf(id string) string {
	return "gmcp1_ask-" + id + "_" + base64.RawURLEncoding.EncodeToString([]byte("claude-opus/web-r1")) + "_" +
		legacyMAC("gordon-mcp/v2/plan/"+id+"/claude-opus/web-r1")
}

// legacyAskAsOf is the deterministic ask token naming its agent Gordon
// minted for task id's claude-opus Session (the former MintAskAs).
func legacyAskAsOf(id string) string {
	return "gmcp1_ask-" + id + "_" + base64.RawURLEncoding.EncodeToString([]byte("claude-opus")) + "_" +
		legacyMAC("gordon-mcp/v2/ask-agent/"+id+"/claude-opus")
}

// legacyAsk and legacyAskAs are task 2080's deterministic ask tokens.
var legacyAsk, legacyAskAs = legacyAskOf("2080"), legacyAskAsOf("2080")

// TestAuthenticateRefusesDeterministicAskTokens: the ask tokens Gordon
// minted before they were tied to their ask, which never expired and are
// written in Sessions' logs, are refused under the very key that signed
// them, with or without their agent, under the version 2 contexts and the
// version 1 ones before them, and so are the version 2 planning tokens;
// Verify refuses them too.
func TestAuthenticateRefusesDeterministicAskTokens(t *testing.T) {
	k := keyring(t)
	agent := base64.RawURLEncoding.EncodeToString([]byte("claude-opus"))
	for name, token := range map[string]string{
		"v2 ask":       legacyAsk,
		"v2 ask agent": legacyAskAs,
		"v1 ask":       "gmcp1_ask-2080_" + legacyMAC("gordon-mcp/v1/ask/2080"),
		"v1 ask agent": "gmcp1_ask-2080_" + agent + "_" + legacyMAC("gordon-mcp/v1/ask-agent/2080/claude-opus"),
		"v2 plan":      legacyPlanOf("2080"),
	} {
		if m := askHookToken.FindStringSubmatch(token); m == nil {
			t.Fatalf("%s: %q is no ask token's shape", name, token)
		}
		if p, err := k.Authenticate(token); !errors.Is(err, errBadToken) || p != (Principal{}) {
			t.Errorf("%s: Authenticate = %+v, %v; want errBadToken", name, p, err)
		}
		if task, err := k.Verify(token); !errors.Is(err, errBadToken) || task != 0 {
			t.Errorf("%s: Verify = %d, %v; want errBadToken", name, task, err)
		}
	}
}

// TestAuthenticateRefusesAskMACsElsewhere: an ask token's MAC passes for
// no task or identity token, nor theirs for an ask token, and a malformed
// ask id is refused.
func TestAuthenticateRefusesAskMACsElsewhere(t *testing.T) {
	k := keyring(t)
	ask, err := k.MintAskFor(2080, "claude-opus", "web-r1")
	if err != nil {
		t.Fatal(err)
	}
	askMAC := ask[len(ask)-macLength:]
	taskMAC := k.Mint(2080)[len("gmcp1_2080_"):]
	triage, err := k.MintIdentity(IdentityClusterTriage)
	if err != nil {
		t.Fatal(err)
	}
	identityMAC := triage[len(triage)-macLength:]
	for name, token := range map[string]string{
		"task MAC as ask":     "gmcp1_ask-2080_" + taskMAC,
		"ask MAC as task":     "gmcp1_2080_" + askMAC,
		"identity MAC as ask": "gmcp1_ask-2080_" + identityMAC,
		"no task":             "gmcp1_ask-_" + askMAC,
		"zero task":           "gmcp1_ask-0_" + askMAC,
		"truncated MAC":       "gmcp1_ask-2080_" + askMAC[:10],
	} {
		if p, err := k.Authenticate(token); !errors.Is(err, errBadToken) || p != (Principal{}) {
			t.Errorf("%s: Authenticate = %+v, %v; want errBadToken", name, p, err)
		}
	}
}
