package profile

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// withAccounts is Defaults with claude-code's accounts and default.
func withAccounts(accounts map[string]string, def string) Config {
	cfg := Defaults()
	r := cfg.Runners["claude-code"]
	r.Accounts, r.DefaultAccount = accounts, def
	cfg.Runners["claude-code"] = r
	return cfg
}

var twoAccounts = map[string]string{"primary": "claude-oauth-primary", "secondary": "claude-oauth-secondary"}

func TestValidateRunnersAccounts(t *testing.T) {
	cases := map[string]struct {
		accounts map[string]string
		def      string
		want     string
	}{
		"none":              {nil, "", ""},
		"listed default":    {twoAccounts, "primary", ""},
		"no default":        {twoAccounts, "", ""},
		"unlisted default":  {twoAccounts, "tertiary", `runners: claude-code: default_account "tertiary" is not one of its accounts`},
		"default, no list":  {nil, "primary", `runners: claude-code: default_account "primary" is not one of its accounts`},
		"reserved auto":     {map[string]string{"auto": "s"}, "", `runners: claude-code: account "auto" is reserved`},
		"empty secret":      {map[string]string{"primary": ""}, "", `runners: claude-code: account "primary" has no credential Secret`},
		"upper case":        {map[string]string{"Primary": "s"}, "", `runners: claude-code: account "Primary" is not a lower-case label of at most 63 characters`},
		"empty name":        {map[string]string{"": "s"}, "", `runners: claude-code: account "" is not a lower-case label of at most 63 characters`},
		"trailing dash":     {map[string]string{"a-": "s"}, "", `runners: claude-code: account "a-" is not a lower-case label of at most 63 characters`},
		"63 characters":     {map[string]string{strings.Repeat("a", 63): "s"}, "", ""},
		"64 characters":     {map[string]string{strings.Repeat("a", 64): "s"}, "", `runners: claude-code: account "` + strings.Repeat("a", 64) + `" is not a lower-case label of at most 63 characters`},
		"inner dash, digit": {map[string]string{"team-2": "s"}, "team-2", ""},
		"secret, space":     {map[string]string{"primary": " claude-oauth"}, "", `runners: claude-code: account "primary": credential Secret " claude-oauth" is not a DNS subdomain name`},
		"secret, upper":     {map[string]string{"primary": "Claude_OAuth"}, "", `runners: claude-code: account "primary": credential Secret "Claude_OAuth" is not a DNS subdomain name`},
		"secret, dotted":    {map[string]string{"primary": "claude.oauth-1"}, "", ""},
		"shared secret":     {map[string]string{"primary": "claude-oauth", "secondary": "claude-oauth"}, "", `runners: claude-code: accounts "primary" and "secondary" share credential Secret "claude-oauth"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := withAccounts(c.accounts, c.def).ValidateRunners()
			if c.want == "" && err != nil || c.want != "" && (err == nil || err.Error() != c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestRunnerCredential(t *testing.T) {
	plain := Runner{CredentialSecret: "claude-oauth"}
	listed := Runner{CredentialSecret: "claude-oauth", Accounts: twoAccounts}
	defaulted := Runner{CredentialSecret: "claude-oauth", Accounts: twoAccounts, DefaultAccount: "secondary"}
	cases := []struct {
		name         string
		runner       Runner
		choice       string
		secret, acct string
		ok           bool
	}{
		{"no accounts, no choice", plain, "", "claude-oauth", "", true},
		{"no accounts ignore a choice", plain, "primary", "claude-oauth", "", true},
		{"choice", defaulted, "primary", "claude-oauth-primary", "primary", true},
		{"default without a choice", defaulted, "", "claude-oauth-secondary", "secondary", true},
		{"credential_secret without a choice nor a default", listed, "", "claude-oauth", "", true},
		{"unlisted choice", defaulted, "tertiary", "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			secret, acct, ok := c.runner.Credential(c.choice)
			if secret != c.secret || acct != c.acct || ok != c.ok {
				t.Fatalf("Credential(%q) = %q, %q, %v; want %q, %q, %v", c.choice, secret, acct, ok, c.secret, c.acct, c.ok)
			}
		})
	}
}

func TestRunnerOfAndAccountNames(t *testing.T) {
	cfg := withAccounts(twoAccounts, "primary")
	r, ok := cfg.RunnerOf(defaultVariant)
	if !ok || !slices.Equal(r.AccountNames(), []string{"primary", "secondary"}) {
		t.Fatalf("RunnerOf(%s) = %v %v, want claude-code's two accounts", defaultVariant, r.AccountNames(), ok)
	}
	if _, ok := cfg.RunnerOf("nobody"); ok {
		t.Fatal("RunnerOf(nobody) found a runner")
	}
	v := cfg.Variants[defaultVariant]
	v.Runner = "gone"
	cfg.Variants[defaultVariant] = v
	if _, ok := cfg.RunnerOf(defaultVariant); ok {
		t.Fatal("RunnerOf found a runner the configuration does not list")
	}
}

func TestRunnerDecodesAccounts(t *testing.T) {
	var cfg Config
	raw := `{"runners":{"claude-code":{"accounts":{"primary":"claude-oauth-primary"},"default_account":"primary"}}}`
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatal(err)
	}
	r := cfg.Runners["claude-code"]
	if r.Accounts["primary"] != "claude-oauth-primary" || r.DefaultAccount != "primary" {
		t.Fatalf("runner = %+v, want primary's Secret and default", r)
	}
}
