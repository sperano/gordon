package mcp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

var testKey = []byte(strings.Repeat("k", MinKeyBytes))

func keyring(t *testing.T) *Keyring {
	t.Helper()
	k, err := NewKeyring(testKey)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestNewKeyringRefusesShortKey(t *testing.T) {
	if _, err := NewKeyring(testKey[:MinKeyBytes-1]); !errors.Is(err, ErrShortKey) {
		t.Fatalf("err %v, want ErrShortKey", err)
	}
}

func TestMintIsTheHMACOfTheTask(t *testing.T) {
	h := hmac.New(sha256.New, testKey)
	h.Write([]byte("gordon-mcp/v2/task/2080"))
	want := "gmcp1_2080_" + base64.RawURLEncoding.EncodeToString(h.Sum(nil))
	if got := keyring(t).Mint(2080); got != want {
		t.Fatalf("Mint = %q, want %q", got, want)
	}
}

func TestVerifyReturnsTheMintedTask(t *testing.T) {
	k := keyring(t)
	if task, err := k.Verify(k.Mint(2080)); err != nil || task != 2080 {
		t.Fatalf("Verify = %d, %v; want 2080", task, err)
	}
}

// TestVerifyReadsMACsHoldingTheSeparator: base64url uses "_", so some
// tasks' MACs contain the separator; the first task whose MAC does must
// verify like any other.
func TestVerifyReadsMACsHoldingTheSeparator(t *testing.T) {
	k := keyring(t)
	for task := int64(1); task < 1000; task++ {
		token := k.Mint(task)
		if strings.Count(token, "_") <= 2 {
			continue
		}
		if got, err := k.Verify(token); err != nil || got != task {
			t.Fatalf("Verify(%q) = %d, %v; want %d", token, got, err, task)
		}
		return
	}
	t.Fatal("no task below 1000 has a MAC holding the separator")
}

func TestVerifyRefusesForgedTokens(t *testing.T) {
	k := keyring(t)
	other, err := NewKeyring([]byte(strings.Repeat("o", MinKeyBytes)))
	if err != nil {
		t.Fatal(err)
	}
	mac := strings.SplitN(k.Mint(2080), "_", 3)[2]
	for name, token := range map[string]string{
		"empty":           "",
		"other key":       other.Mint(2080),
		"other task":      "gmcp1_2081_" + mac,
		"leading zero":    "gmcp1_02080_" + mac,
		"zero task":       "gmcp1_0_" + mac,
		"minted zero":     k.Mint(0),
		"minted negative": k.Mint(-1),
		"negative task":   "gmcp1_-2080_" + mac,
		"other prefix":    "gmcp2_2080_" + mac,
		"extra part":      k.Mint(2080) + "_x",
		"bad base64":      "gmcp1_2080_" + mac[:len(mac)-1] + "!",
		"truncated mac":   "gmcp1_2080_" + mac[:10],
		"no mac":          "gmcp1_2080",
		"not a number":    "gmcp1_x_" + mac,
		"padded encoding": "gmcp1_2080_" + mac + "=",
	} {
		if task, err := k.Verify(token); !errors.Is(err, errBadToken) || task != 0 {
			t.Errorf("%s: Verify(%q) = %d, %v; want errBadToken", name, token, task, err)
		}
	}
}

// TestVerifyRefusesAVersion1Token: a task token minted under the version
// 1 context, which named a task by its key (an imported task's former
// Vikunja id), is refused, whatever task it names.
func TestVerifyRefusesAVersion1Token(t *testing.T) {
	h := hmac.New(sha256.New, testKey)
	h.Write([]byte("gordon-mcp/v1/task/2080"))
	old := "gmcp1_2080_" + base64.RawURLEncoding.EncodeToString(h.Sum(nil))
	if task, err := keyring(t).Verify(old); !errors.Is(err, errBadToken) || task != 0 {
		t.Fatalf("Verify(v1 token) = %d, %v; want errBadToken", task, err)
	}
}
