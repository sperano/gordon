package mcp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestMintAskIsTheHMACOfTheProject(t *testing.T) {
	h := hmac.New(sha256.New, testKey)
	h.Write([]byte("gordon-mcp/v1/ask/gordon"))
	want := "gmcp1_ask-gordon_" + base64.RawURLEncoding.EncodeToString(h.Sum(nil))
	got, err := keyring(t).MintAsk("gordon")
	if err != nil || got != want {
		t.Fatalf("MintAsk = %q, %v; want %q", got, err, want)
	}
}

func TestMintAskRefusesMalformedProjects(t *testing.T) {
	for _, name := range []string{"", "a_b", "-gordon", ".gordon", "a/b", "gör", strings.Repeat("p", maxProjectName+1)} {
		if token, err := keyring(t).MintAsk(name); !errors.Is(err, ErrBadProject) || token != "" {
			t.Errorf("MintAsk(%q) = %q, %v; want ErrBadProject", name, token, err)
		}
	}
	if _, err := keyring(t).MintAsk(strings.Repeat("p", maxProjectName)); err != nil {
		t.Errorf("MintAsk(longest) = %v", err)
	}
}

// TestAuthenticateNamesTheAskProject: an ask token authenticates its
// project's Session, and Verify (the session store, the message route)
// refuses it like an identity token.
func TestAuthenticateNamesTheAskProject(t *testing.T) {
	k := keyring(t)
	token, err := k.MintAsk("hollingsworth")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := k.Authenticate(token); err != nil || p != (Principal{Project: "hollingsworth"}) {
		t.Errorf("Authenticate = %+v, %v", p, err)
	}
	if task, err := k.Verify(token); !errors.Is(err, errBadToken) || task != 0 {
		t.Errorf("Verify = %d, %v; want errBadToken", task, err)
	}
}

// TestAuthenticateRefusesForgedAskTokens: another project's or another
// key's MAC, a task's or an identity's MAC under an ask name, or an ask
// MAC under a malformed project authenticates no one.
func TestAuthenticateRefusesForgedAskTokens(t *testing.T) {
	k := keyring(t)
	other, err := NewKeyring([]byte(strings.Repeat("o", MinKeyBytes)))
	if err != nil {
		t.Fatal(err)
	}
	gordon, _ := k.MintAsk("gordon")
	otherGordon, _ := other.MintAsk("gordon")
	triage, _ := k.MintIdentity(IdentityClusterTriage)
	askMAC := strings.SplitN(gordon, "_", 3)[2]
	taskMAC := strings.SplitN(k.Mint(2080), "_", 3)[2]
	identityMAC := strings.SplitN(triage, "_", 3)[2]
	for name, token := range map[string]string{
		"other key":           otherGordon,
		"other project":       "gmcp1_ask-portal_" + askMAC,
		"task MAC":            "gmcp1_ask-gordon_" + taskMAC,
		"identity MAC":        "gmcp1_ask-gordon_" + identityMAC,
		"ask MAC as task":     "gmcp1_2080_" + askMAC,
		"empty project":       "gmcp1_ask-_" + askMAC,
		"malformed project":   "gmcp1_ask-.gordon_" + askMAC,
		"truncated MAC":       "gmcp1_ask-gordon_" + askMAC[:10],
		"ask MAC as identity": "gmcp1_cluster-triage_" + askMAC,
	} {
		if p, err := k.Authenticate(token); !errors.Is(err, errBadToken) || p != (Principal{}) {
			t.Errorf("%s: Authenticate = %+v, %v; want errBadToken", name, p, err)
		}
	}
}
