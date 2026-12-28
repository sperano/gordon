package dispatch_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// restartVariant is the variant of the restarted runs, of claude-code.
const restartVariant = "claude-opus"

// accountTask is failedTask run on account's Secret, labelled account.
func accountTask(account, secret string) kelos.Task {
	t := failedTask()
	t.Metadata.Labels[dispatch.AccountLabel] = account
	t.Spec.Worker.Credentials = &kelos.Credentials{Type: "oauth", SecretRef: &kelos.Ref{Name: secret}}
	return t
}

// accountProf is the stopped run's profile on account.
func accountProf(account, secret string) profile.Resolved {
	return profile.Resolved{Variant: restartVariant, CredentialType: "oauth", CredentialSecret: secret, Account: account}
}

// TestOffAccountMoved: a restart's copy on an account the settings no
// longer offer moves to its runner's default account (credential_secret,
// with no account label, without a default), its profile recording the
// account replaced; a copy on an account still offered, on the default
// itself, of a variant routing does not know or with no account label is
// left as it is.
func TestOffAccountMoved(t *testing.T) {
	cases := []struct {
		name, def, variant string
		task               kelos.Task
		off                []string
		secret, account    string
		replaced           string
	}{
		{"off: the default", primary, restartVariant, accountTask(secondary, secondarySecret), []string{secondary},
			primarySecret, primary, secondary},
		{"off without a default: credential_secret", "", restartVariant, accountTask(secondary, secondarySecret),
			[]string{secondary}, "claude-oauth", "", secondary},
		{"another account off", primary, restartVariant, accountTask(secondary, secondarySecret), []string{primary},
			secondarySecret, secondary, ""},
		{"the default while off", secondary, restartVariant, accountTask(secondary, secondarySecret),
			[]string{secondary}, secondarySecret, secondary, ""},
		{"unknown variant", primary, "nope", accountTask(secondary, secondarySecret), []string{secondary},
			secondarySecret, secondary, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.task
			prof := accountProf(secondary, secondarySecret)
			prof.Variant = tc.variant
			got, p := dispatch.OffAccountMoved(src, prof, accountRouting(tc.def), tc.off)
			if p.CredentialSecret != tc.secret || p.Account != tc.account || p.AccountOff != tc.replaced {
				t.Errorf("profile credential %q account %q off %q, want %q %q %q", p.CredentialSecret, p.Account,
					p.AccountOff, tc.secret, tc.account, tc.replaced)
			}
			c := got.Spec.Worker.Credentials
			if c.Type != "oauth" || c.SecretRef == nil || c.SecretRef.Name != tc.secret {
				t.Errorf("credentials %+v, want oauth %q", c, tc.secret)
			}
			if label, ok := got.Metadata.Labels[dispatch.AccountLabel]; label != tc.account || ok != (tc.account != "") {
				t.Errorf("account label %q (set %v), want %q", label, ok, tc.account)
			}
			if !reflect.DeepEqual(src, accountTask(secondary, secondarySecret)) {
				t.Errorf("the stopped Task changed: %+v", src)
			}
		})
	}
}

// TestOffAccountMovedWithoutSecret: a runner with neither a default
// account nor a credential_secret moves the copy to no Secret at all.
func TestOffAccountMovedWithoutSecret(t *testing.T) {
	routing := accountRouting("")
	r := routing.Runners["claude-code"]
	r.CredentialSecret = ""
	routing.Runners["claude-code"] = r
	got, p := dispatch.OffAccountMoved(accountTask(secondary, secondarySecret), accountProf(secondary, secondarySecret),
		routing, []string{secondary})
	if c := got.Spec.Worker.Credentials; c.SecretRef != nil || c.Type != "oauth" {
		t.Errorf("credentials %+v, want oauth with no Secret", c)
	}
	if p.CredentialSecret != "" || p.Account != "" || p.AccountOff != secondary {
		t.Errorf("profile %+v", p)
	}
}

// TestOffAccountMovedWithoutCredentials: a copy whose worker names no
// credentials takes the profile's credential type with the default
// account's Secret, and the stopped Task keeps no credentials.
func TestOffAccountMovedWithoutCredentials(t *testing.T) {
	const credentialType = "api-key"
	src := accountTask(secondary, secondarySecret)
	src.Spec.Worker.Credentials = nil
	prof := accountProf(secondary, secondarySecret)
	prof.CredentialType = credentialType
	got, p := dispatch.OffAccountMoved(src, prof, accountRouting(primary), []string{secondary})
	want := kelos.Credentials{Type: credentialType, SecretRef: &kelos.Ref{Name: primarySecret}}
	if c := got.Spec.Worker.Credentials; c == nil || !reflect.DeepEqual(*c, want) {
		t.Errorf("credentials %+v, want %+v", c, want)
	}
	if p.CredentialSecret != primarySecret || p.Account != primary || p.AccountOff != secondary {
		t.Errorf("profile credential %q account %q off %q", p.CredentialSecret, p.Account, p.AccountOff)
	}
	if src.Spec.Worker.Credentials != nil {
		t.Errorf("the stopped Task's credentials changed: %+v", src.Spec.Worker.Credentials)
	}
}

// TestOffAccountMovedWithoutLabel: a copy with no account label (a run of
// no account) is left as it is, even with its Secret's account off.
func TestOffAccountMovedWithoutLabel(t *testing.T) {
	src := accountTask(secondary, secondarySecret)
	delete(src.Metadata.Labels, dispatch.AccountLabel)
	prof := accountProf("", secondarySecret)
	got, p := dispatch.OffAccountMoved(src, prof, accountRouting(primary), []string{secondary})
	if !reflect.DeepEqual(got, src) || !reflect.DeepEqual(p, prof) {
		t.Errorf("moved to %+v, profile %+v", got, p)
	}
}

// TestPrepareMovesARestartOffAnOffAccount: a restart command's copy of a
// run on an account the settings no longer offer runs on the default.
func TestPrepareMovesARestartOffAnOffAccount(t *testing.T) {
	src := accountTask(secondary, secondarySecret)
	id := run.Identity{Family: run.TaskImplement, Project: "sillage", Variant: restartVariant, TaskID: 5,
		GordonTaskID: 5, Retry: 1}
	dec := route.Decision{Outcome: route.Dispatch, Families: []route.FamilyDecision{{Family: run.TaskCommand,
		Outcome: route.Dispatch, Runs: []route.Run{{Name: id.Name(), Identity: id, RestartOf: &src,
			Profile: accountProf(secondary, secondarySecret)}}}}}
	p := dispatch.Preparer{Builder: dispatch.Builder{Routing: accountRouting(primary)}}
	p.Prepare(context.Background(), restartInbox, event.Event{}, route.State{OffAccounts: []string{secondary}}, &dec)
	rn := dec.Families[0].Runs[0]
	if got := rn.Task.Spec.Worker.Credentials.SecretRef.Name; got != primarySecret {
		t.Errorf("secretRef %q, want %q", got, primarySecret)
	}
	if got := rn.Task.Metadata.Labels[dispatch.AccountLabel]; got != primary {
		t.Errorf("account label %q, want %q", got, primary)
	}
	if rn.Profile.Account != primary || rn.Profile.AccountOff != secondary {
		t.Errorf("profile account %q off %q", rn.Profile.Account, rn.Profile.AccountOff)
	}
}
