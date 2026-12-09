package graph

import (
	"context"

	"github.com/sperano/gordon/internal/limits"
)

// accountLimits reads the configured accounts' limit stops and successes
// since limits.Lookback and assesses them at r's clock.
func (r *Resolver) accountLimits(ctx context.Context) ([]AccountLimit, error) {
	now := r.now()
	activity, err := r.Store.AccountActivitySince(ctx, now.Add(-limits.Lookback))
	if err != nil {
		return nil, err
	}
	statuses := limits.Assess(limits.Accounts(r.Routing), activity, now)
	out := make([]AccountLimit, len(statuses))
	for i, s := range statuses {
		out[i] = AccountLimitOf(s)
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
	return AccountLimit{Credential: s.Credential, Runner: s.Runner, State: AccountLimitState(s.State),
		Windows: windows, LastSuccessAt: s.LastSuccess}
}
