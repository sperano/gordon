package settings

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
)

// accountsConfig has claude-code list primary (its default) and
// secondary, and codex list secondary and codex-only, without a default.
func accountsConfig() profile.Config {
	return profile.Config{Runners: map[string]profile.Runner{
		"claude-code": {Accounts: map[string]string{"primary": "claude-oauth-primary", "secondary": "claude-oauth-secondary"},
			DefaultAccount: "primary"},
		"codex": {Accounts: map[string]string{"secondary": "codex-oauth-secondary", "codex-only": "codex-oauth-only"}},
	}}
}

// TestValidateAccountsAccepts: accounts a runner lists, off or on until
// a date, a default account left on with no end, and no settings.
func TestValidateAccountsAccepts(t *testing.T) {
	for name, a := range map[string]route.AccountSettings{
		"none":                  nil,
		"off":                   {"secondary": {}},
		"on until a date":       {"secondary": {Enabled: true, EnabledUntil: "2027-01-31"}, "codex-only": {}},
		"default on, no end":    {"primary": {Enabled: true}},
		"listed by another one": {"codex-only": {Enabled: true, EnabledUntil: "2027-02-28"}},
	} {
		if err := ValidateAccounts(accountsConfig(), a); err != nil {
			t.Errorf("%s: %v, want accepted", name, err)
		}
	}
}

// TestValidateAccountsRefusals: an account no runner lists, a date that
// does not parse, and a runner's default account turned off or given an
// end, each with its message; the first account by name is reported.
func TestValidateAccountsRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		a    route.AccountSettings
		want string
	}{
		"unknown": {route.AccountSettings{"tertiary": {Enabled: true}},
			`invalid account settings: account "tertiary": no runner lists it`},
		"bad date": {route.AccountSettings{"secondary": {Enabled: true, EnabledUntil: "2027-02-30"}},
			`invalid account settings: account "secondary": enabled_until "2027-02-30": want a date, 2006-01-02`},
		"default off": {route.AccountSettings{"primary": {}},
			`invalid account settings: account "primary": runner claude-code's default_account cannot be turned off`},
		"default with an end": {route.AccountSettings{"primary": {Enabled: true, EnabledUntil: "2027-01-31"}},
			`invalid account settings: account "primary": runner claude-code's default_account cannot be turned off`},
		"first by name": {route.AccountSettings{"zz": {}, "primary": {}},
			`invalid account settings: account "primary": runner claude-code's default_account cannot be turned off`},
	} {
		err := ValidateAccounts(accountsConfig(), tc.a)
		if !errors.Is(err, ErrInvalidAccounts) || err.Error() != tc.want {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}
