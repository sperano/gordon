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

// hmacOf is the HMAC-SHA256 of msg under testKey, in base64url.
func hmacOf(msg string) string {
	h := hmac.New(sha256.New, testKey)
	h.Write([]byte(msg))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// enc is s in base64url, unpadded.
func enc(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

// TestMintAskForNamesItsAsk: the agent and the request key in base64url,
// then the HMAC of the task, the agent and the request under the
// ask-request context; it matches the ask hook's pattern and
// authenticates as the ask of that agent under that request, which Verify
// (a task token's routes) refuses.
func TestMintAskForNamesItsAsk(t *testing.T) {
	k := keyring(t)
	for _, c := range []struct{ name, agent string }{{"with its agent", "claude-opus"}, {"without an agent", ""}} {
		t.Run(c.name, func(t *testing.T) {
			token, err := k.MintAskFor(2080, c.agent, "web-r1:2")
			if err != nil {
				t.Fatal(err)
			}
			want := "gmcp1_ask-2080_" + enc(c.agent+"|web-r1:2") + "_" +
				hmacOf("gordon-mcp/v2/ask-request/2080/"+c.agent+"/web-r1:2")
			if token != want {
				t.Fatalf("MintAskFor = %q, want %q", token, want)
			}
			if m := askHookToken.FindStringSubmatch(token); m == nil || m[1] != "2080" {
				t.Errorf("ask hook pattern does not take %q", token)
			}
			wantP := Principal{Task: 2080, Ask: true, Agent: c.agent, Request: "web-r1:2"}
			if p, err := k.Authenticate(token); err != nil || p != wantP {
				t.Errorf("Authenticate = %+v, %v; want %+v", p, err, wantP)
			}
			if task, err := k.Verify(token); !errors.Is(err, errBadToken) || task != 0 {
				t.Errorf("Verify = %d, %v; want errBadToken", task, err)
			}
		})
	}
}

// TestMintAskForRefusesBadArguments: an agent that is no agent name, or a
// request that is no command key, gets no token.
func TestMintAskForRefusesBadArguments(t *testing.T) {
	for _, c := range []struct{ agent, request string }{
		{"claude opus", "web-r1"}, {"claude|opus", "web-r1"}, {"claude-opus", ""}, {"claude-opus", "a/b"},
		{"claude-opus", "a|b"}, {"claude-opus", strings.Repeat("k", event.MaxCommandKeyLength+1)},
	} {
		if token, err := keyring(t).MintAskFor(2080, c.agent, c.request); err == nil || token != "" {
			t.Errorf("MintAskFor(%q, %q) = %q, %v; want an error", c.agent, c.request, token, err)
		}
	}
}

// TestAuthenticateRefusesForgedAskForTokens: the task, the agent and the
// request are under the MAC, and its context is the ask-request one: no
// other ask, agent or task passes, and neither a planning nor an
// agent-bound ask token's MAC makes one, nor the reverse.
func TestAuthenticateRefusesForgedAskForTokens(t *testing.T) {
	k := keyring(t)
	token, err := k.MintAskFor(2080, "claude-opus", "web-r1")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := k.MintPlan(2080, "claude-opus", "web-r1")
	if err != nil {
		t.Fatal(err)
	}
	as := legacyAskAs
	mac, planMAC, asMAC := token[len(token)-macLength:], plan[len(plan)-macLength:], as[len(as)-macLength:]
	for name, forged := range map[string]string{
		"other request":          "gmcp1_ask-2080_" + enc("claude-opus|web-r2") + "_" + mac,
		"other agent":            "gmcp1_ask-2080_" + enc("codex|web-r1") + "_" + mac,
		"agent dropped":          "gmcp1_ask-2080_" + enc("|web-r1") + "_" + mac,
		"other task":             "gmcp1_ask-2081_" + enc("claude-opus|web-r1") + "_" + mac,
		"planning MAC as ask":    "gmcp1_ask-2080_" + enc("claude-opus|web-r1") + "_" + planMAC,
		"agent MAC as ask":       "gmcp1_ask-2080_" + enc("claude-opus|web-r1") + "_" + asMAC,
		"ask MAC as planning":    "gmcp1_ask-2080_" + enc("claude-opus/web-r1") + "_" + mac,
		"ask MAC as agent-bound": "gmcp1_ask-2080_" + enc("claude-opus") + "_" + mac,
		"empty request":          "gmcp1_ask-2080_" + enc("claude-opus|") + "_" + mac,
		"request not a key":      "gmcp1_ask-2080_" + enc("claude-opus|a b") + "_" + mac,
		"agent no name":          "gmcp1_ask-2080_" + enc("a b|web-r1") + "_" + mac,
		"second separator":       "gmcp1_ask-2080_" + enc("claude-opus|web|r1") + "_" + mac,
	} {
		if p, err := k.Authenticate(forged); !errors.Is(err, errBadToken) || p != (Principal{}) {
			t.Errorf("%s: Authenticate = %+v, %v; want errBadToken", name, p, err)
		}
	}
}

// TestAuthenticateRefusesMalformedAskForTokens: an ask token tied to its
// ask whose MAC is right for what it names is still refused when its
// agent and request are no canonical base64url (trailing bits set, or a
// character outside the alphabet), or when its task id is padded with a
// zero or is zero.
func TestAuthenticateRefusesMalformedAskForTokens(t *testing.T) {
	k := keyring(t)
	// 19 bytes: their base64url ends in a character holding 4 unused bits.
	const named = "claude-opus|web-r12"
	token, err := k.MintAskFor(2080, "claude-opus", "web-r12")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.Authenticate(token); err != nil {
		t.Fatalf("Authenticate(%q) = %v, want accepted", token, err)
	}
	mac := token[len(token)-macLength:]
	middle := enc(named)
	trailing := middle[:len(middle)-1] + string(middle[len(middle)-1]+1)
	if raw, err := base64.RawURLEncoding.DecodeString(trailing); err != nil || string(raw) != named {
		t.Fatalf("%q decodes to %q, %v; want %q", trailing, raw, err, named)
	}
	macOf := func(id string) string {
		return base64.RawURLEncoding.EncodeToString(k.askRequestMAC(id, "claude-opus", "web-r12"))
	}
	for name, forged := range map[string]string{
		"non-canonical base64": "gmcp1_ask-2080_" + trailing + "_" + mac,
		"malformed base64":     "gmcp1_ask-2080_" + middle[:len(middle)-1] + "!_" + mac,
		"padded task id":       "gmcp1_ask-02080_" + middle + "_" + macOf("02080"),
		"zero task id":         "gmcp1_ask-0_" + middle + "_" + macOf("0"),
	} {
		if p, err := k.Authenticate(forged); !errors.Is(err, errBadToken) || p != (Principal{}) {
			t.Errorf("%s: Authenticate = %+v, %v; want errBadToken", name, p, err)
		}
	}
}

// TestMintTurn: a planning request's turn gets its planning token, any
// other ask's its own token naming the Session's variant, or no agent
// when the variant is no agent name; a planning request of such a
// variant gets none.
func TestMintTurn(t *testing.T) {
	k := keyring(t)
	mint := func(token string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	for _, c := range []struct {
		name string
		turn Turn
		want string
	}{
		{"ask", Turn{Task: 2080, Variant: "claude-opus", Request: "k1"}, mint(k.MintAskFor(2080, "claude-opus", "k1"))},
		{"ask of no agent name", Turn{Task: 2080, Variant: "claude opus", Request: "k1"}, mint(k.MintAskFor(2080, "", "k1"))},
		{"planning", Turn{Task: 2080, Variant: "claude-opus", Request: "k1", Planning: true},
			mint(k.MintPlan(2080, "claude-opus", "k1"))},
	} {
		if got, err := k.MintTurn(c.turn); err != nil || got != c.want {
			t.Errorf("%s: MintTurn = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	for name, turn := range map[string]Turn{
		"planning of no agent name": {Task: 2080, Variant: "claude opus", Request: "k1", Planning: true},
		"no command key":            {Task: 2080, Variant: "claude-opus", Request: "a b"},
	} {
		if got, err := k.MintTurn(turn); err == nil || got != "" {
			t.Errorf("%s: MintTurn = %q, %v; want an error", name, got, err)
		}
	}
}

// TestMintSessionIsTheHMACOfTheProject: gmcp1_session-<project>_<MAC>,
// the MAC under the ask-session context; VerifySession reads the project
// back, a name holding the token separator included.
func TestMintSessionIsTheHMACOfTheProject(t *testing.T) {
	k := keyring(t)
	for _, project := range []string{"gordon", "my_project.v2", strings.Repeat("p", maxSessionProject)} {
		token, err := k.MintSession(project)
		if err != nil {
			t.Fatal(err)
		}
		if want := "gmcp1_session-" + project + "_" + hmacOf("gordon-mcp/v1/ask-session/"+project); token != want {
			t.Fatalf("MintSession(%q) = %q, want %q", project, token, want)
		}
		if got, err := k.VerifySession(token); err != nil || got != project {
			t.Errorf("VerifySession(%q) = %q, %v; want %q", token, got, err, project)
		}
	}
}

// TestMintSessionRefusesNoProjectName: a name a project cannot have gets
// no credential.
func TestMintSessionRefusesNoProjectName(t *testing.T) {
	for _, project := range []string{"", "a b", "a/b", strings.Repeat("p", maxSessionProject+1)} {
		if token, err := keyring(t).MintSession(project); !errors.Is(err, ErrBadProject) || token != "" {
			t.Errorf("MintSession(%q) = %q, %v; want ErrBadProject", project, token, err)
		}
	}
}

// TestSessionCredentialReachesNothingElse: the credential is no task,
// identity or ask token (Authenticate and Verify refuse it), and
// VerifySession refuses every other token, another project's MAC and
// another key's credential.
func TestSessionCredentialReachesNothingElse(t *testing.T) {
	k := keyring(t)
	session, err := k.MintSession("gordon")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := k.Authenticate(session); !errors.Is(err, errBadToken) || p != (Principal{}) {
		t.Errorf("Authenticate = %+v, %v; want errBadToken", p, err)
	}
	if task, err := k.Verify(session); !errors.Is(err, errBadToken) || task != 0 {
		t.Errorf("Verify = %d, %v; want errBadToken", task, err)
	}
	other, err := NewKeyring([]byte(strings.Repeat("o", MinKeyBytes)))
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := other.MintSession("gordon")
	if err != nil {
		t.Fatal(err)
	}
	identity, err := k.MintIdentity(IdentityGlobalChat)
	if err != nil {
		t.Fatal(err)
	}
	ask, err := k.MintAskFor(2080, "claude-opus", "k1")
	if err != nil {
		t.Fatal(err)
	}
	mac := session[len(session)-macLength:]
	for name, token := range map[string]string{
		"task token": k.Mint(2080), "identity token": identity, "ask token": ask, "another key's": foreign,
		"other project": "gmcp1_session-hollingsworth_" + mac, "no project": "gmcp1_session-_" + mac,
		"short MAC": session[:len(session)-1], "no separator": "gmcp1_session-gordon" + mac, "empty": "",
		"no prefix": strings.TrimPrefix(session, "gmcp1_"),
	} {
		if got, err := k.VerifySession(token); !errors.Is(err, errBadToken) || got != "" {
			t.Errorf("%s: VerifySession = %q, %v; want errBadToken", name, got, err)
		}
	}
}
