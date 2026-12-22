package limits_test

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/limits"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/store"
)

var (
	now     = time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)
	claude  = limits.Account{Credential: "claude-oauth", Runner: "claude-code"}
	codex   = limits.Account{Credential: "codex-oauth", Runner: "codex"}
	weekly  = now.Add(-3 * time.Hour)
	resetAt = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
)

func epoch(t time.Time) string { return strconv.FormatInt(t.Unix(), 10) }

func at(t time.Time) *time.Time { return &t }

func TestAccountsAreTheOAuthSecretsOnce(t *testing.T) {
	c := profile.Config{Runners: map[string]profile.Runner{
		"opencode":      {Type: "opencode", CredentialType: "none"},
		"codex":         {Type: "codex", CredentialType: "oauth", CredentialSecret: "codex-oauth"},
		"claude-code":   {Type: "claude-code", CredentialType: "oauth", CredentialSecret: "claude-oauth"},
		"claude-code-b": {Type: "claude-code-b", CredentialType: "oauth", CredentialSecret: "claude-oauth"},
		"no-secret":     {Type: "x", CredentialType: "oauth"},
		"api-key":       {Type: "y", CredentialType: "api-key", CredentialSecret: "anthropic-key"},
	}}
	want := []limits.Account{claude, codex}
	if got := limits.Accounts(c); !reflect.DeepEqual(got, want) {
		t.Errorf("Accounts = %+v, want %+v", got, want)
	}
}

func TestDefaultsHaveTheClaudeAndChatGPTAccounts(t *testing.T) {
	want := []limits.Account{claude, codex}
	if got := limits.Accounts(profiletest.Defaults()); !reflect.DeepEqual(got, want) {
		t.Errorf("Accounts(Defaults) = %+v, want %+v", got, want)
	}
}

// TestRunnerAccountsAreEachTheirSecret: a runner listing accounts has
// one account per Secret, named and its default marked, and not its
// credential_secret; a runner without accounts keeps its one.
func TestRunnerAccountsAreEachTheirSecret(t *testing.T) {
	c := profile.Config{Runners: map[string]profile.Runner{
		"codex": {Type: "codex", CredentialType: "oauth", CredentialSecret: "codex-oauth"},
		"claude-code": {Type: "claude-code", CredentialType: "oauth", CredentialSecret: "claude-oauth",
			Accounts:       map[string]string{"secondary": "claude-oauth-secondary", "primary": "claude-oauth-primary"},
			DefaultAccount: "secondary"},
	}}
	want := []limits.Account{
		{Credential: "claude-oauth-primary", Runner: "claude-code", Name: "primary"},
		{Credential: "claude-oauth-secondary", Runner: "claude-code", Name: "secondary", Default: true},
		codex,
	}
	if got := limits.Accounts(c); !reflect.DeepEqual(got, want) {
		t.Errorf("Accounts = %+v, want %+v", got, want)
	}
}

// TestRunnerAccountsWithoutADefaultKeepTheCredentialSecret: a runner
// listing accounts but no default account runs its tasks that choose none
// on its credential_secret, which stays an unnamed account.
func TestRunnerAccountsWithoutADefaultKeepTheCredentialSecret(t *testing.T) {
	c := profile.Config{Runners: map[string]profile.Runner{
		"claude-code": {Type: "claude-code", CredentialType: "oauth", CredentialSecret: "claude-oauth",
			Accounts: map[string]string{"primary": "claude-oauth-primary"}},
	}}
	want := []limits.Account{
		{Credential: "claude-oauth", Runner: "claude-code"},
		{Credential: "claude-oauth-primary", Runner: "claude-code", Name: "primary"},
	}
	if got := limits.Accounts(c); !reflect.DeepEqual(got, want) {
		t.Errorf("Accounts = %+v, want %+v", got, want)
	}
}

func TestAccountWithoutActivityIsUnknown(t *testing.T) {
	other := store.AccountActivity{Credential: "removed-oauth", LastSuccess: at(weekly)}
	got := limits.Assess([]limits.Account{codex}, []store.AccountActivity{other}, now)
	want := []limits.Status{{Account: codex, State: limits.Unknown, Windows: []limits.Window{}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Assess = %+v, want %+v", got, want)
	}
}

func TestStopWithNoSuccessSinceIsTheActiveAccountLimited(t *testing.T) {
	act := store.AccountActivity{Credential: "claude-oauth", LastSuccess: at(weekly.Add(-time.Minute)),
		Stops: []store.LimitStop{{Type: "weekly", ResetsAt: epoch(resetAt), At: weekly}}}
	got := limits.Assess([]limits.Account{claude}, []store.AccountActivity{act}, now)
	want := []limits.Status{{Account: claude, State: limits.Limited, LastSuccess: act.LastSuccess,
		Windows: []limits.Window{{Type: "weekly", StoppedAt: weekly, ResetsAt: resetAt, ResetKnown: true, Active: true}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Assess = %+v, want %+v", got, want)
	}
}

func TestStopFollowedBySuccessIsInactive(t *testing.T) {
	act := store.AccountActivity{Credential: "claude-oauth", LastSuccess: at(weekly.Add(time.Minute)),
		Stops: []store.LimitStop{{Type: "weekly", ResetsAt: epoch(resetAt), At: weekly}}}
	got := limits.Assess([]limits.Account{claude}, []store.AccountActivity{act}, now)
	want := []limits.Status{{Account: claude, State: limits.Inactive, LastSuccess: act.LastSuccess,
		Windows: []limits.Window{{Type: "weekly", StoppedAt: weekly, ResetsAt: resetAt, ResetKnown: true}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Assess = %+v, want %+v", got, want)
	}
}

func TestSuccessAtTheStopsInstantLeavesItActive(t *testing.T) {
	act := store.AccountActivity{Credential: "codex-oauth", LastSuccess: at(weekly),
		Stops: []store.LimitStop{{Type: "five_hour", ResetsAt: epoch(now.Add(time.Hour)), At: weekly}}}
	if got := limits.Assess([]limits.Account{codex}, []store.AccountActivity{act}, now); got[0].State != limits.Limited {
		t.Errorf("state %s, want LIMITED", got[0].State)
	}
}

func TestResetStopsAreClear(t *testing.T) {
	act := store.AccountActivity{Credential: "codex-oauth",
		Stops: []store.LimitStop{{Type: "five_hour", ResetsAt: epoch(now), At: now.Add(-5 * time.Hour)}}}
	got := limits.Assess([]limits.Account{codex}, []store.AccountActivity{act}, now)
	want := []limits.Status{{Account: codex, State: limits.Clear, Windows: []limits.Window{}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Assess = %+v, want %+v", got, want)
	}
}

func TestStopWithoutResetHoldsAnHour(t *testing.T) {
	recent := now.Add(-30 * time.Minute)
	act := store.AccountActivity{Credential: "claude-oauth", Stops: []store.LimitStop{
		{At: recent},
		{Type: "weekly", ResetsAt: "soon", At: now.Add(-2 * time.Hour)},
	}}
	got := limits.Assess([]limits.Account{claude}, []store.AccountActivity{act}, now)
	want := []limits.Status{{Account: claude, State: limits.Limited,
		Windows: []limits.Window{{StoppedAt: recent, ResetsAt: recent.Add(time.Hour), Active: true}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Assess = %+v, want %+v (the unparsable reset held an hour and passed)", got, want)
	}
	if limits.UnknownResetHold != time.Hour {
		t.Errorf("UnknownResetHold = %s, want the restart fallback's hour", limits.UnknownResetHold)
	}
}

// TestZeroOrNegativeResetHoldsAnHour: a reset at or before the epoch is
// no reset time, not one long passed.
func TestZeroOrNegativeResetHoldsAnHour(t *testing.T) {
	recent := now.Add(-30 * time.Minute)
	for _, reset := range []string{"0", "-5"} {
		act := store.AccountActivity{Credential: "claude-oauth", Stops: []store.LimitStop{{Type: "weekly", ResetsAt: reset, At: recent}}}
		got := limits.Assess([]limits.Account{claude}, []store.AccountActivity{act}, now)
		want := []limits.Status{{Account: claude, State: limits.Limited,
			Windows: []limits.Window{{Type: "weekly", StoppedAt: recent, ResetsAt: recent.Add(time.Hour), Active: true}}}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("reset %q: Assess = %+v, want %+v", reset, got, want)
		}
	}
}

func TestActiveStopAmongInactiveOnesIsLimited(t *testing.T) {
	success := now.Add(-2 * time.Hour)
	act := store.AccountActivity{Credential: "claude-oauth", LastSuccess: &success, Stops: []store.LimitStop{
		{Type: "five_hour", ResetsAt: epoch(now.Add(time.Hour)), At: now.Add(-time.Hour)},
		{Type: "weekly", ResetsAt: epoch(resetAt), At: now.Add(-3 * time.Hour)},
	}}
	got := limits.Assess([]limits.Account{claude}, []store.AccountActivity{act}, now)[0]
	if got.State != limits.Limited || len(got.Windows) != 2 || !got.Windows[0].Active || got.Windows[1].Active {
		t.Errorf("Assess = %+v, want LIMITED with the five_hour window active and the weekly one not", got)
	}
}

func TestStatusesFollowTheAccountsOrder(t *testing.T) {
	acts := []store.AccountActivity{{Credential: "codex-oauth", LastSuccess: at(weekly)}}
	got := limits.Assess([]limits.Account{claude, codex}, acts, now)
	if len(got) != 2 || got[0].Account != claude || got[0].State != limits.Unknown ||
		got[1].Account != codex || got[1].State != limits.Clear {
		t.Errorf("Assess = %+v, want claude UNKNOWN then codex CLEAR", got)
	}
}
