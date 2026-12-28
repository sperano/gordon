package dispatch_test

import (
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// withOff is s with the global settings leaving the accounts off.
func withOff(s sample, off ...string) sample {
	s.state.OffAccounts = off
	return s
}

// TestOffAccountFallsBackOnTheDefault: a row, or a linked row, choosing an
// account the global settings no longer offer runs on its runner's
// default account, not refused, and its profile records the choice it
// replaced; a row choosing an account still offered, or the default
// itself, keeps it and records none.
func TestOffAccountFallsBackOnTheDefault(t *testing.T) {
	task := withAccountRow(taskUpdated(blockedTask(gordonID), "claude-opus"), secondary)
	cases := []struct {
		name            string
		def             string
		sample          sample
		family          run.Family
		secret, account string
		off             string
	}{
		{"task row off", primary, withOff(task, secondary), run.TaskImplement, primarySecret, primary, secondary},
		{"linked row off", primary, withOff(withLinkedRow(prComment(), route.Resources{Account: secondary}), secondary),
			run.PRFollowUp, primarySecret, primary, secondary},
		{"off without a default: credential_secret", "", withOff(task, secondary), run.TaskImplement, "claude-oauth", "",
			secondary},
		{"another account off", primary, withOff(task, primary), run.TaskImplement, secondarySecret, secondary, ""},
		{"the default chosen while off", secondary, withOff(task, secondary), run.TaskImplement, secondarySecret,
			secondary, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rn, _ := preparedWith(t, accountRouting(tc.def), accountConfig(t), tc.sample, tc.family)
			p := rn.Profile
			if p.CredentialSecret != tc.secret || p.Account != tc.account || p.AccountOff != tc.off {
				t.Errorf("profile credential %q account %q off %q, want %q %q %q", p.CredentialSecret, p.Account,
					p.AccountOff, tc.secret, tc.account, tc.off)
			}
			if got := rn.Task.Spec.Worker.Credentials.SecretRef.Name; got != tc.secret {
				t.Errorf("secretRef %q, want %q", got, tc.secret)
			}
			if label, ok := rn.Task.Metadata.Labels[dispatch.AccountLabel]; label != tc.account || ok != (tc.account != "") {
				t.Errorf("account label %q (set %v), want %q", label, ok, tc.account)
			}
		})
	}
}

// TestOffUnlistedAccountStillRefuses: an account its runner no longer
// lists refuses the run task-spec-unknown-account even when the settings
// also have it off.
func TestOffUnlistedAccountStillRefuses(t *testing.T) {
	b := dispatch.Builder{Routing: accountRouting(primary), Config: accountConfig(t)}
	s := withOff(withAccountRow(taskUpdated(blockedTask(gordonID), "claude-opus"), "tertiary"), "tertiary")
	fd := decided(t, b, s, run.TaskImplement)
	want := dispatch.ReasonPrefix + dispatch.CodeUnknownAccount
	if fd.Outcome != route.Reject || fd.Reason != want || len(fd.Runs) != 0 {
		t.Fatalf("%s %s with %d runs, want reject %s", fd.Outcome, fd.Reason, len(fd.Runs), want)
	}
}
