package graph

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/limits"
	"github.com/sperano/gordon/internal/usage"
)

// UsageReader reads an account's usage from its provider
// (usage.Prober): nil when it has no token for the account.
type UsageReader interface {
	Read(ctx context.Context, credential, runner string) *usage.Report
}

// accountLimits reads the configured accounts' limit stops and successes
// since limits.Lookback and assesses them at r's clock, but for the
// accounts the global settings do not offer (offAccounts) that are not
// their runner's default (accountChoices).
func (r *Resolver) accountLimits(ctx context.Context) ([]AccountLimit, error) {
	now := r.now()
	off, err := r.offAccounts(ctx)
	if err != nil {
		return nil, err
	}
	activity, err := r.Store.AccountActivitySince(ctx, now.Add(-limits.Lookback))
	if err != nil {
		return nil, err
	}
	statuses := limits.Assess(limits.Accounts(r.Routing), activity, now)
	out := make([]AccountLimit, 0, len(statuses))
	for _, s := range statuses {
		if s.Name == "" || s.Default || !slices.Contains(off, s.Name) {
			out = append(out, AccountLimitOf(s))
		}
	}
	return out, nil
}

// AccountLimitOf is an account's status as the API answers it.
func AccountLimitOf(s limits.Status) AccountLimit {
	windows := make([]LimitWindow, len(s.Windows))
	for i, w := range s.Windows {
		windows[i] = LimitWindow{Type: w.Type, StoppedAt: w.StoppedAt, ResetsAt: w.ResetsAt,
			ResetKnown: w.ResetKnown, Active: w.Active}
	}
	return AccountLimit{Credential: s.Credential, Runner: s.Runner, Account: optional(s.Name), Default: s.Default,
		State: AccountLimitState(s.State), Windows: windows, LastSuccessAt: s.LastSuccess}
}

// accountUsage is a's usage as the provider reported it, nil without a
// reader or a reading.
func (r *Resolver) accountUsage(ctx context.Context, a *AccountLimit) *AccountUsage {
	if r.Usage == nil {
		return nil
	}
	rep := r.Usage.Read(ctx, a.Credential, a.Runner)
	if rep == nil {
		return nil
	}
	return AccountUsageOf(*rep)
}

// AccountUsageOf is a usage reading as the API answers it.
func AccountUsageOf(rep usage.Report) *AccountUsage {
	out := &AccountUsage{State: UsageState(rep.State), Plan: rep.Plan, ReadAt: rep.ReadAt,
		Windows: make([]UsageWindow, len(rep.Windows))}
	if rep.Err != nil {
		out.Error = rep.Err.Error()
	}
	if rep.Account != "" {
		out.Account = &rep.Account
	}
	for i, w := range rep.Windows {
		out.Windows[i] = UsageWindow{Type: w.Type, UsedPercent: w.UsedPercent}
		if !w.ResetsAt.IsZero() {
			out.Windows[i].ResetsAt = &w.ResetsAt
		}
	}
	return out
}

// githubRateLimits are the App installation's rate limits the worker
// last read, by resource.
func (r *Resolver) githubRateLimits(ctx context.Context) ([]GitHubRateLimit, error) {
	rows, err := r.Store.GitHubRateLimits(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]GitHubRateLimit, len(rows))
	for i, l := range rows {
		out[i] = GitHubRateLimit{Resource: l.Resource, Limit: l.Limit, Remaining: l.Remaining, Used: l.Used,
			ResetsAt: l.ResetsAt, ReadAt: l.ReadAt}
	}
	return out, nil
}
