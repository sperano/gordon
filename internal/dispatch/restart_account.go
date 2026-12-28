package dispatch

import (
	"maps"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
)

// OffAccountMoved is t, a restart's copy of a stopped run's Task, and
// prof, its run's profile, moved off an account the global settings no
// longer offer (offAccounts), as a built run is (offeredChoice): a Task
// whose account label names an account its variant's runner lists, that
// is not the runner's default and is off, takes the runner's default
// account (its credential_secret when there is no default), and prof
// records the account it replaced (profile.Resolved.AccountOff). Any
// other Task, and one of a variant or runner routing does not know, is
// returned as it is. The labels and the worker are copied, never shared
// with t.
func OffAccountMoved(t kelos.Task, prof profile.Resolved, routing profile.Config, offAccounts []string) (kelos.Task, profile.Resolved) {
	account := t.Metadata.Labels[AccountLabel]
	runner, known := routing.RunnerOf(prof.Variant)
	if account == "" || !known || t.Spec.Worker == nil {
		return t, prof
	}
	choice, off := offeredChoice(runner, account, offAccounts)
	if off == "" {
		return t, prof
	}
	secret, name, _ := runner.Credential(choice)
	t.Metadata.Labels = maps.Clone(t.Metadata.Labels)
	delete(t.Metadata.Labels, AccountLabel)
	if name != "" {
		t.Metadata.Labels[AccountLabel] = name
	}
	w := *t.Spec.Worker
	c := kelos.Credentials{Type: prof.CredentialType}
	if w.Credentials != nil {
		c = *w.Credentials
	}
	c.SecretRef = nil
	if secret != "" {
		c.SecretRef = &kelos.Ref{Name: secret}
	}
	w.Credentials, t.Spec.Worker = &c, &w
	prof.CredentialSecret, prof.Account, prof.AccountOff = secret, name, off
	return t, prof
}
