package profile

import (
	"fmt"
	"maps"
	"regexp"
	"slices"

	"k8s.io/apimachinery/pkg/util/validation"
)

// AccountAuto is reserved: no runner may name an account "auto", which
// keeps the name free for a later choice of the account with the most
// room.
const AccountAuto = "auto"

// MaxAccountLength bounds an account name: it is a Kubernetes label
// value on the run's Task (dispatch.AccountLabel).
const MaxAccountLength = 63

// accountName is a valid account name: lower-case letters, digits and
// inner dashes, a Kubernetes label value and a DNS label alike.
var accountName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// AccountNames are the runner's account names, sorted; none for a runner
// without accounts.
func (r Runner) AccountNames() []string {
	return slices.Sorted(maps.Keys(r.Accounts))
}

// Credential is the credential Secret of a run of r whose task chooses
// account ("" for no choice), and the account it is: the chosen
// account's Secret, else the default account's, else CredentialSecret
// with no account. A runner without accounts ignores the choice: its runs
// all take CredentialSecret. ok is false for a choice r does not list.
func (r Runner) Credential(account string) (secret, name string, ok bool) {
	if len(r.Accounts) == 0 {
		return r.CredentialSecret, "", true
	}
	if account == "" {
		account = r.DefaultAccount
	}
	if account == "" {
		return r.CredentialSecret, "", true
	}
	secret, ok = r.Accounts[account]
	if !ok {
		return "", "", false
	}
	return secret, account, true
}

// RunnerOf is the runner of the agent variant, false for an unknown
// variant or runner.
func (c Config) RunnerOf(variant string) (Runner, bool) {
	v, ok := c.Variants[variant]
	if !ok {
		return Runner{}, false
	}
	r, ok := c.Runners[v.Runner]
	return r, ok
}

// validateAccounts refuses a runner's accounts that name an invalid or
// reserved account, an empty or invalid Secret or one another account
// already maps to (two accounts on one Secret would share its
// subscription but count as two budgets), and a default account the
// runner does not list.
func validateAccounts(name string, r Runner) error {
	owner := map[string]string{}
	for _, account := range r.AccountNames() {
		secret := r.Accounts[account]
		switch {
		case len(account) > MaxAccountLength || !accountName.MatchString(account):
			return fmt.Errorf("runners: %s: account %q is not a lower-case label of at most %d characters",
				name, account, MaxAccountLength)
		case account == AccountAuto:
			return fmt.Errorf("runners: %s: account %q is reserved", name, account)
		case secret == "":
			return fmt.Errorf("runners: %s: account %q has no credential Secret", name, account)
		case len(validation.IsDNS1123Subdomain(secret)) > 0:
			return fmt.Errorf("runners: %s: account %q: credential Secret %q is not a DNS subdomain name",
				name, account, secret)
		case owner[secret] != "":
			return fmt.Errorf("runners: %s: accounts %q and %q share credential Secret %q",
				name, owner[secret], account, secret)
		}
		owner[secret] = account
	}
	if _, ok := r.Accounts[r.DefaultAccount]; r.DefaultAccount != "" && !ok {
		return fmt.Errorf("runners: %s: default_account %q is not one of its accounts", name, r.DefaultAccount)
	}
	return nil
}
