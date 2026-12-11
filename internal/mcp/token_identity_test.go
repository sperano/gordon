package mcp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestMintIdentityIsTheHMACOfTheIdentity(t *testing.T) {
	h := hmac.New(sha256.New, testKey)
	h.Write([]byte("gordon-mcp/v1/identity/cluster-triage"))
	want := "gmcp1_cluster-triage_" + base64.RawURLEncoding.EncodeToString(h.Sum(nil))
	got, err := keyring(t).MintIdentity(IdentityClusterTriage)
	if err != nil || got != want {
		t.Fatalf("MintIdentity = %q, %v; want %q", got, err, want)
	}
}

func TestMintIdentityRefusesUnknownIdentities(t *testing.T) {
	for _, name := range []string{"", "triage", "2080"} {
		if token, err := keyring(t).MintIdentity(name); !errors.Is(err, ErrUnknownIdentity) || token != "" {
			t.Errorf("MintIdentity(%q) = %q, %v; want ErrUnknownIdentity", name, token, err)
		}
	}
}

func TestAuthenticateTellsTasksFromIdentities(t *testing.T) {
	k := keyring(t)
	triage, err := k.MintIdentity(IdentityClusterTriage)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := k.Authenticate(triage); err != nil || p != (Principal{Identity: IdentityClusterTriage}) {
		t.Errorf("Authenticate(identity) = %+v, %v", p, err)
	}
	if p, err := k.Authenticate(k.Mint(2080)); err != nil || p != (Principal{Task: 2080}) {
		t.Errorf("Authenticate(task) = %+v, %v", p, err)
	}
}

// TestVerifyRefusesIdentityTokens: the session store and the message
// route verify task tokens only; an identity token reaches neither.
func TestVerifyRefusesIdentityTokens(t *testing.T) {
	k := keyring(t)
	triage, err := k.MintIdentity(IdentityClusterTriage)
	if err != nil {
		t.Fatal(err)
	}
	if task, err := k.Verify(triage); !errors.Is(err, errBadToken) || task != 0 {
		t.Fatalf("Verify(identity) = %d, %v; want errBadToken", task, err)
	}
}

// TestAuthenticateRefusesForgedIdentityTokens: a task's MAC under an
// identity's name, an identity's MAC under a task's or another name, or
// another key's identity token, authenticates no one.
func TestAuthenticateRefusesForgedIdentityTokens(t *testing.T) {
	k := keyring(t)
	other, err := NewKeyring([]byte(strings.Repeat("o", MinKeyBytes)))
	if err != nil {
		t.Fatal(err)
	}
	triage, _ := k.MintIdentity(IdentityClusterTriage)
	otherTriage, _ := other.MintIdentity(IdentityClusterTriage)
	identityMAC := strings.SplitN(triage, "_", 3)[2]
	taskMAC := strings.SplitN(k.Mint(2080), "_", 3)[2]
	for name, token := range map[string]string{
		"other key":               otherTriage,
		"task MAC, identity name": "gmcp1_cluster-triage_" + taskMAC,
		"identity MAC, task":      "gmcp1_2080_" + identityMAC,
		"identity MAC, unknown":   "gmcp1_triage_" + identityMAC,
		"truncated MAC":           "gmcp1_cluster-triage_" + identityMAC[:10],
		"bad base64":              "gmcp1_cluster-triage_" + identityMAC + "!",
	} {
		if p, err := k.Authenticate(token); !errors.Is(err, errBadToken) || p != (Principal{}) {
			t.Errorf("%s: Authenticate = %+v, %v; want errBadToken", name, p, err)
		}
	}
}

// TestWorkstationTokenIsAnIdentityToken: the workstation's token is its
// identity's HMAC, authenticates the identity, and passes neither for a
// task token (the session store, the message route) nor for the triage.
func TestWorkstationTokenIsAnIdentityToken(t *testing.T) {
	k := keyring(t)
	h := hmac.New(sha256.New, testKey)
	h.Write([]byte("gordon-mcp/v1/identity/workstation"))
	want := "gmcp1_workstation_" + base64.RawURLEncoding.EncodeToString(h.Sum(nil))
	token, err := k.MintIdentity(IdentityWorkstation)
	if err != nil || token != want {
		t.Fatalf("MintIdentity = %q, %v; want %q", token, err, want)
	}
	if p, err := k.Authenticate(token); err != nil || p != (Principal{Identity: IdentityWorkstation}) {
		t.Errorf("Authenticate = %+v, %v", p, err)
	}
	if task, err := k.Verify(token); !errors.Is(err, errBadToken) || task != 0 {
		t.Errorf("Verify = %d, %v; want errBadToken", task, err)
	}
	triageMAC := strings.SplitN(must(k.MintIdentity(IdentityClusterTriage)), "_", 3)[2]
	if p, err := k.Authenticate("gmcp1_workstation_" + triageMAC); !errors.Is(err, errBadToken) || p != (Principal{}) {
		t.Errorf("triage MAC as workstation: %+v, %v", p, err)
	}
}

func must(s string, err error) string {
	if err != nil {
		panic(err)
	}
	return s
}
