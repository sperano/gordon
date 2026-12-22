package dispatch_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// The account fixture's accounts and their Secrets.
const (
	primary         = "primary"
	secondary       = "secondary"
	primarySecret   = "claude-oauth-primary"
	secondarySecret = "claude-oauth-secondary"
)

// accountRouting is the routing defaults with claude-code's two accounts
// and default def ("" for none).
func accountRouting(def string) profile.Config {
	cfg := profiletest.Defaults()
	r := cfg.Runners["claude-code"]
	r.Accounts = map[string]string{primary: primarySecret, secondary: secondarySecret}
	r.DefaultAccount = def
	cfg.Runners["claude-code"] = r
	return cfg
}

// accountConfig is the fixture granting the accounts' Secrets to every
// profile.
func accountConfig(t *testing.T) dispatch.Config {
	t.Helper()
	cfg := fixture(t)
	cfg.CommonSecrets = append(slices.Clone(cfg.CommonSecrets), primarySecret, secondarySecret)
	return cfg
}

// withAccountRow is s with its task row choosing account.
func withAccountRow(s sample, account string) sample {
	return withRow(s, route.Resources{Account: account})
}

// TestRowAccountMatchesGoldens: a task row's account gives the run its
// Secret and the account label, the rest of the Task the golden's of no
// account; a linked task's does the same for a run on its pull request.
func TestRowAccountMatchesGoldens(t *testing.T) {
	b := dispatch.Builder{Routing: accountRouting(primary), Config: accountConfig(t)}
	linked := *linkedTask()
	linked.Resources = route.Resources{Account: secondary}
	pr := prComment()
	pr.state.PRTask = &linked
	cases := []struct {
		golden string
		sample sample
		family run.Family
		mode   profile.Mode
	}{
		{"implement-row-account", withAccountRow(taskUpdated(blockedTask(gordonID), "claude-opus"), secondary),
			run.TaskImplement, profile.ModeImplement},
		{"pr-followup-row-account", pr, run.PRFollowUp, profile.ModeFollowUp},
	}
	for _, tc := range cases {
		t.Run(tc.golden, func(t *testing.T) { matchBuiltGoldenWith(t, b, tc.golden, tc.sample, tc.family, tc.mode) })
	}
}

// TestAccountFallbacks: the run's Secret and account, recorded in its
// profile and on its Task, at each step: the row's choice, the runner's
// default, the runner's credential_secret; a runner without accounts
// ignores the row's choice.
func TestAccountFallbacks(t *testing.T) {
	task := func(variant, account string) sample {
		return withAccountRow(taskUpdated(blockedTask(gordonID), variant), account)
	}
	cases := []struct {
		name            string
		routing         profile.Config
		sample          sample
		secret, account string
	}{
		{"row choice over the default", accountRouting(primary), task("claude-opus", secondary), secondarySecret, secondary},
		{"default without a choice", accountRouting(secondary), task("claude-opus", ""), secondarySecret, secondary},
		{"unread row takes the default", accountRouting(primary), taskUpdated(blockedTask(gordonID), "claude-opus"),
			primarySecret, primary},
		{"credential_secret without a choice nor a default", accountRouting(""), task("claude-opus", ""), "claude-oauth", ""},
		{"no accounts: today's credential", profiletest.Defaults(), task("claude-opus", ""), "claude-oauth", ""},
		{"runner without accounts ignores the choice", accountRouting(primary), task("gpt-sol", primary), "codex-oauth", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rn, _ := preparedWith(t, tc.routing, accountConfig(t), tc.sample, run.TaskImplement)
			if rn.Profile.CredentialSecret != tc.secret || rn.Profile.Account != tc.account {
				t.Errorf("profile credential %q account %q, want %q %q", rn.Profile.CredentialSecret, rn.Profile.Account,
					tc.secret, tc.account)
			}
			if got := rn.Task.Spec.Worker.Credentials.SecretRef.Name; got != tc.secret {
				t.Errorf("secretRef %q, want %q", got, tc.secret)
			}
			label, ok := rn.Task.Metadata.Labels[dispatch.AccountLabel]
			if label != tc.account || ok != (tc.account != "") {
				t.Errorf("account label %q (set %v), want %q", label, ok, tc.account)
			}
		})
	}
}

// TestUnknownAccountRefusesTask: a row, or a linked row, naming an account
// its runner no longer lists refuses the run with its own code, rather
// than falling back on the default.
func TestUnknownAccountRefusesTask(t *testing.T) {
	b := dispatch.Builder{Routing: accountRouting(primary), Config: accountConfig(t)}
	want := dispatch.ReasonPrefix + dispatch.CodeUnknownAccount
	fd := decided(t, b, withAccountRow(taskUpdated(blockedTask(gordonID), "claude-opus"), "tertiary"), run.TaskImplement)
	if fd.Outcome != route.Reject || fd.Reason != want || len(fd.Runs) != 0 {
		t.Fatalf("task: %s %s with %d runs, want reject %s", fd.Outcome, fd.Reason, len(fd.Runs), want)
	}
	linked := *linkedTask()
	linked.Resources = route.Resources{Account: "tertiary"}
	pr := prComment()
	pr.state.PRTask = &linked
	fd = decided(t, b, pr, run.PRFollowUp)
	if fd.Outcome != route.Reject || fd.Reason != want || len(fd.Runs) != 0 {
		t.Fatalf("linked: %s %s with %d runs, want reject %s", fd.Outcome, fd.Reason, len(fd.Runs), want)
	}
}

// TestAccountSecretMustBeGranted: an account's Secret no profile grants
// refuses the Task, as any other Secret.
func TestAccountSecretMustBeGranted(t *testing.T) {
	b := dispatch.Builder{Routing: accountRouting(primary), Config: fixture(t)}
	fd := decided(t, b, taskUpdated(blockedTask(gordonID), "claude-opus"), run.TaskImplement)
	want := dispatch.ReasonPrefix + dispatch.CodeSecretNotGranted
	if fd.Outcome != route.Reject || fd.Reason != want || len(fd.Runs) != 0 {
		t.Fatalf("%s %s with %d runs, want reject %s", fd.Outcome, fd.Reason, len(fd.Runs), want)
	}
}
