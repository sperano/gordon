package mcp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestMintAskIsTheHMACOfTheTask(t *testing.T) {
	h := hmac.New(sha256.New, testKey)
	h.Write([]byte("gordon-mcp/v1/ask/2080"))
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
