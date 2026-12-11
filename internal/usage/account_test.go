package usage

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const (
	activeToken = "tok-active"
	otherToken  = "tok-other"
)

// readAccount writes claude-oauth's active token and copies (credential
// suffix -> token), then reads claude-oauth and answers its Account.
func readAccount(t *testing.T, copies map[string]string) string {
	t.Helper()
	now := testNow
	p := newProber(t, claudeOK(), &now)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, activeToken+"\n")
	for name, token := range copies {
		writeToken(t, p.Dir, "claude-oauth-"+name, ClaudeTokenKey, token)
	}
	return p.Read(context.Background(), "claude-oauth", RunnerClaude).Account
}

func TestReadNamesTheAccountWhoseCopyHoldsTheToken(t *testing.T) {
	for _, c := range []struct {
		name   string
		copies map[string]string
		want   string
	}{
		{"primary", map[string]string{"primary": activeToken, "secondary": otherToken}, "primary"},
		{"secondary", map[string]string{"primary": otherToken, "secondary": activeToken + "\n"}, "secondary"},
		{"no match", map[string]string{"primary": otherToken, "secondary": "tok-third"}, ""},
		{"several match", map[string]string{"primary": activeToken, "secondary": activeToken}, ""},
		{"no copy", nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := readAccount(t, c.copies); got != c.want {
				t.Fatalf("Account = %q, want %q", got, c.want)
			}
		})
	}
}

func TestReadNamesTheAccountWithAnEmptyOrMissingCopy(t *testing.T) {
	now := testNow
	p := newProber(t, claudeOK(), &now)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, activeToken)
	writeToken(t, p.Dir, "claude-oauth-primary", ClaudeTokenKey, activeToken)
	// The optional secondary Secret: its directory mounted empty.
	if err := os.Mkdir(filepath.Join(p.Dir, "claude-oauth-secondary"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeToken(t, p.Dir, "claude-oauth-tertiary", ClaudeTokenKey, " \n")
	if got := p.Read(context.Background(), "claude-oauth", RunnerClaude).Account; got != "primary" {
		t.Fatalf("Account = %q, want primary", got)
	}
	// Read as "", the empty copy would match the empty token's hash.
	if got := p.account("claude-oauth", ClaudeTokenKey, sha256.Sum256(nil)); got != "" {
		t.Fatalf("account of the empty token = %q, want none", got)
	}
}

func TestReadSkipsAnUnreadableCopy(t *testing.T) {
	now := testNow
	p := newProber(t, claudeOK(), &now)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, activeToken)
	writeToken(t, p.Dir, "claude-oauth-secondary", ClaudeTokenKey, activeToken)
	// A key that is a directory cannot be read, whatever the user.
	if err := os.MkdirAll(filepath.Join(p.Dir, "claude-oauth-primary", ClaudeTokenKey), 0o700); err != nil {
		t.Fatal(err)
	}
	got := p.Read(context.Background(), "claude-oauth", RunnerClaude)
	if got.State != OK || got.Account != "secondary" {
		t.Fatalf("Read = %+v, want OK of account secondary", got)
	}
}

func TestReadIgnoresOtherCredentialsAndTheBarePrefix(t *testing.T) {
	now := testNow
	p := newProber(t, claudeOK(), &now)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, activeToken)
	writeToken(t, p.Dir, "codex-oauth-primary", ClaudeTokenKey, activeToken)
	writeToken(t, p.Dir, "claude-oauthx", ClaudeTokenKey, activeToken)
	writeToken(t, p.Dir, "claude-oauth-", ClaudeTokenKey, activeToken)
	writeToken(t, p.Dir, "claude-oauth-primary", CodexAuthKey, activeToken)
	if got := p.Read(context.Background(), "claude-oauth", RunnerClaude).Account; got != "" {
		t.Fatalf("Account = %q, want none", got)
	}
}

func TestReadMatchesTheAccountAgainOnACachedReading(t *testing.T) {
	now := testNow
	f := claudeOK()
	p := newProber(t, f, &now)
	writeToken(t, p.Dir, "claude-oauth", ClaudeTokenKey, activeToken)
	writeToken(t, p.Dir, "claude-oauth-primary", ClaudeTokenKey, activeToken)
	if got := p.Read(context.Background(), "claude-oauth", RunnerClaude).Account; got != "primary" {
		t.Fatalf("first Account = %q, want primary", got)
	}
	writeToken(t, p.Dir, "claude-oauth-primary", ClaudeTokenKey, otherToken)
	writeToken(t, p.Dir, "claude-oauth-secondary", ClaudeTokenKey, activeToken)
	now = testNow.Add(time.Second)
	if got := p.Read(context.Background(), "claude-oauth", RunnerClaude).Account; got != "secondary" {
		t.Fatalf("cached Account = %q, want secondary", got)
	}
	if n := f.count(); n != 1 {
		t.Fatalf("%d requests, want the cached reading's 1", n)
	}
}

func TestReadOfAMissingDirectoryNamesNoAccount(t *testing.T) {
	p := &Prober{Dir: filepath.Join(t.TempDir(), "absent")}
	if got := p.account("claude-oauth", ClaudeTokenKey, [32]byte{}); got != "" {
		t.Fatalf("account = %q, want none", got)
	}
}
