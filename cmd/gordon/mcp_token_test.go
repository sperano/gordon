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
	keys, err := mcp.NewKeyring([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	for _, identity := range []string{"cluster-triage", "global-chat", "workstation-claude", "workstation-codex", "workstation-opencode"} {
		var out, errOut bytes.Buffer
		code := run(context.Background(), []string{"mcp-token", identity}, keyEnv(t, key), &out, &errOut)
		want, err := keys.MintIdentity(identity)
		if err != nil || code != exitOK || out.String() != want+"\n" || errOut.Len() != 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, %v; want the token alone", identity, code, out.String(),
				errOut.String(), err)
		}
	}
}

// TestMCPTokenPrintsASessionCredential: session-<project> prints that
// project's ask Session credential, a project name holding a dash or an
// underscore included.
func TestMCPTokenPrintsASessionCredential(t *testing.T) {
	key := strings.Repeat("k", mcp.MinKeyBytes)
	keys, err := mcp.NewKeyring([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	for _, project := range []string{"gordon", "session-x", "my_project"} {
		var out, errOut bytes.Buffer
		code := run(context.Background(), []string{"mcp-token", "session-" + project}, keyEnv(t, key), &out, &errOut)
		want, err := keys.MintSession(project)
		if err != nil || code != exitOK || out.String() != want+"\n" || errOut.Len() != 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, %v; want the credential alone", project, code, out.String(),
				errOut.String(), err)
		}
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
		{"unknown workstation agent", "workstation-root", keyEnv(t, long), `unknown MCP identity \"workstation-root\"`},
		{"bare workstation agent", "claude", keyEnv(t, long), `unknown MCP identity \"claude\"`},
		{"session of no project", "session-", keyEnv(t, long), `session credential: no project name: \"\"`},
		{"session of a bad name", "session-a b", keyEnv(t, long), `session credential: no project name: \"a b\"`},
	} {
		var out, errOut bytes.Buffer
		code := run(context.Background(), []string{"mcp-token", c.identity}, c.env, &out, &errOut)
		if code != exitFailed || out.Len() != 0 || !strings.Contains(errOut.String(), c.want) ||
			!strings.Contains(errOut.String(), `"mode":"mcp-token"`) {
			t.Errorf("%s: exit %d, stdout %q, stderr %s", c.name, code, out.String(), errOut.String())
		}
	}
}
