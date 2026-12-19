// Package limits tells, from the runs' results only, what Gordon knows of
// the agents' subscription accounts: which account a run stopped at its
// limit on, which window (five_hour, weekly) and until when. It reads no
// subscription token and asks no provider, so it learns of a limit only
// once a run failed on it; the share used is internal/usage's, which asks
// the providers when the deployment gives it the tokens.
//
// An account is a credential Secret (claude-oauth, codex-oauth). A
// runner that lists accounts (profile.Runner.Accounts) has one per
// account, each its own Secret (claude-oauth-primary, ...), which a run
// of a task choosing it reads. A runner without accounts has one: every
// run of it reads the active copy, claude-oauth, whichever subscription
// `just kelos-claude-use` copied into it, so Gordon cannot name the
// subscription, only tell whether the one in use now is limited. A limit
// stop with a run on the same Secret succeeding after it was not the
// account in use now (it was switched, or its limit lifted early): it is
// informational. One with no success since is the active account's: it
// needs the owner.
package limits

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/restart"
	"github.com/sperano/gordon/internal/store"
)

// Lookback is how far back the completions are read: the longest window
// (weekly) resets at most a week after its stop, plus a day of margin.
const Lookback = 8 * 24 * time.Hour

// UnknownResetHold is how long a stop with no reset time counts as
// limited: the limit restart's own fallback (restart.DefaultFallback).
const UnknownResetHold = restart.DefaultFallback

// credentialOAuth is the credential type of a subscription account.
const credentialOAuth = "oauth"

// State is what Gordon knows of an account.
type State string

// The states, as the web API's AccountLimitState names them.
const (
	// Unknown: no run on the account succeeded or stopped at a limit
	// within Lookback (other failures do not count).
	Unknown State = "UNKNOWN"
	// Clear: a run succeeded or stopped at a limit within Lookback, no
	// limit stop is still in force.
	Clear State = "CLEAR"
	// Limited: a stop still in force, no run succeeded on the account
	// since: the account in use is limited, the owner is needed.
	Limited State = "LIMITED"
	// Inactive: stops still in force, each followed by a success on the
	// account: not the account in use now; informational.
	Inactive State = "INACTIVE"
)

// Account is a configured subscription account.
type Account struct {
	// Credential is the credential Secret, Runner the runner type using
	// it (claude-code, codex).
	Credential, Runner string
	// Name is the runner's name of the account (primary), "" for the
	// credential_secret of a runner without accounts; Default is the
	// runner's default account.
	Name    string
	Default bool
}

// Window is a limit stop still in force.
type Window struct {
	// Type is the limit-type output, "" when the image reported none.
	Type      string
	StoppedAt time.Time
	// ResetsAt is the reported reset, else StoppedAt plus
	// UnknownResetHold (ResetKnown false).
	ResetsAt   time.Time
	ResetKnown bool
	// Active: no run on the account succeeded since the stop.
	Active bool
}

// Status is an account's assessment.
type Status struct {
	Account
	State   State
	Windows []Window
	// LastSuccess is the account's latest succeeded run within
	// Lookback, nil for none.
	LastSuccess *time.Time
}

// Accounts are the configured runners' subscription accounts, ordered by
// credential: each oauth credential Secret once, with the runner type of
// the first runner (by name) using it. A runner with accounts has its
// accounts' Secrets, and its credential_secret only without a default
// account, when its runs of tasks that choose none read it
// (runnerAccounts).
func Accounts(c profile.Config) []Account {
	var out []Account
	for _, n := range slices.Sorted(maps.Keys(c.Runners)) {
		r := c.Runners[n]
		if r.CredentialType != credentialOAuth {
			continue
		}
		for _, a := range runnerAccounts(r) {
			if a.Credential != "" && !slices.ContainsFunc(out, func(b Account) bool { return b.Credential == a.Credential }) {
				out = append(out, a)
			}
		}
	}
	slices.SortFunc(out, func(a, b Account) int { return cmp.Compare(a.Credential, b.Credential) })
	return out
}

// runnerAccounts are r's accounts: one per listed account, plus its
// unnamed credential_secret's when it has no default account (the Secret
// of its runs of tasks that choose none, profile.Runner.Credential);
// without accounts, the credential_secret's alone.
func runnerAccounts(r profile.Runner) []Account {
	unnamed := Account{Credential: r.CredentialSecret, Runner: r.Type}
	if len(r.Accounts) == 0 {
		return []Account{unnamed}
	}
	out := make([]Account, 0, len(r.Accounts)+1)
	if r.DefaultAccount == "" {
		out = append(out, unnamed)
	}
	for _, name := range r.AccountNames() {
		out = append(out, Account{Credential: r.Accounts[name], Runner: r.Type, Name: name, Default: name == r.DefaultAccount})
	}
	return out
}

// Assess is each account's status at now from the activity read since
// now less Lookback, in the order of accounts.
func Assess(accounts []Account, activity []store.AccountActivity, now time.Time) []Status {
	out := make([]Status, len(accounts))
	for i, a := range accounts {
		out[i] = Status{Account: a, State: Unknown, Windows: []Window{}}
		j := slices.IndexFunc(activity, func(x store.AccountActivity) bool { return x.Credential == a.Credential })
		if j >= 0 {
			out[i] = assess(a, activity[j], now)
		}
	}
	return out
}

// assess is one account's status from its activity.
func assess(a Account, act store.AccountActivity, now time.Time) Status {
	s := Status{Account: a, State: Clear, Windows: []Window{}, LastSuccess: act.LastSuccess}
	for _, stop := range act.Stops {
		w := window(stop, act.LastSuccess)
		if !w.ResetsAt.After(now) {
			continue
		}
		s.Windows = append(s.Windows, w)
		switch {
		case w.Active:
			s.State = Limited
		case s.State == Clear:
			s.State = Inactive
		}
	}
	return s
}

// window is a stop as a window: its reset, and whether no success
// followed it.
func window(stop store.LimitStop, lastSuccess *time.Time) Window {
	w := Window{Type: stop.Type, StoppedAt: stop.At, Active: lastSuccess == nil || !lastSuccess.After(stop.At)}
	if s, err := strconv.ParseInt(stop.ResetsAt, 10, 64); err == nil && s > 0 {
		w.ResetsAt, w.ResetKnown = time.Unix(s, 0).UTC(), true
	} else {
		w.ResetsAt = stop.At.Add(UnknownResetHold)
	}
	return w
}
