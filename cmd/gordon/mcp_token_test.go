package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/mcp"
)

// keyEnv is an environment whose GORDON_MCP_KEY_FILE holds key.
func keyEnv(t *testing.T, key string) func(string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte(key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return func(k string) string {
		if k == "GORDON_MCP_KEY_FILE" {
			return path
		}
		return ""
	}
}

func TestMCPTokenPrintsTheIdentityToken(t *testing.T) {
	key := strings.Repeat("k", mcp.MinKeyBytes)
	var out, errOut bytes.Buffer
	code := run(context.Background(), []string{"mcp-token", "cluster-triage"}, keyEnv(t, key), &out, &errOut)
	keys, err := mcp.NewKeyring([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := keys.MintIdentity(mcp.IdentityClusterTriage)
	if code != exitOK || out.String() != want+"\n" || errOut.Len() != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q; want the token alone", code, out.String(), errOut.String())
	}
}

func TestMCPTokenPrintsTheAskToken(t *testing.T) {
	key := strings.Repeat("k", mcp.MinKeyBytes)
	var out, errOut bytes.Buffer
	code := run(context.Background(), []string{"mcp-token", "ask-gordon"}, keyEnv(t, key), &out, &errOut)
	keys, err := mcp.NewKeyring([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := keys.MintAsk("gordon")
	if code != exitOK || out.String() != want+"\n" || errOut.Len() != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q; want the token alone", code, out.String(), errOut.String())
	}
	if p, err := keys.Authenticate(want); err != nil || p != (mcp.Principal{Project: "gordon"}) {
		t.Fatalf("Authenticate = %+v, %v; want project gordon", p, err)
	}
}

func TestMCPTokenFailures(t *testing.T) {
	long := strings.Repeat("k", mcp.MinKeyBytes)
	for _, c := range []struct {
		name, identity string
		env            func(string) string
		want           string
	}{
		{"no key", "cluster-triage", func(string) string { return "" }, "GORDON_MCP_KEY_FILE is required"},
		{"short key", "cluster-triage", keyEnv(t, "short"), "GORDON_MCP_KEY_FILE: want at least 32 bytes"},
		{"unknown identity", "root", keyEnv(t, long), `unknown MCP identity \"root\"`},
		{"no project", "ask-", keyEnv(t, long), `invalid MCP ask project \"\"`},
		{"bad project", "ask-a_b", keyEnv(t, long), `invalid MCP ask project \"a_b\"`},
	} {
		var out, errOut bytes.Buffer
		code := run(context.Background(), []string{"mcp-token", c.identity}, c.env, &out, &errOut)
		if code != exitFailed || out.Len() != 0 || !strings.Contains(errOut.String(), c.want) ||
			!strings.Contains(errOut.String(), `"mode":"mcp-token"`) {
			t.Errorf("%s: exit %d, stdout %q, stderr %s", c.name, code, out.String(), errOut.String())
		}
	}
}
