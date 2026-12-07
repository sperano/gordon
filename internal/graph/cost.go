package graph

import (
	"context"

	"github.com/sperano/gordon/internal/runcost"
	"github.com/sperano/gordon/internal/store"
)

// cost reads what a Vikunja task's runs cost, from its most recent
// MaxTaskRunStreams streams.
func (r *Resolver) cost(ctx context.Context, vikunjaID int) (*TaskCost, error) {
	v, err := r.Store.TaskUsage(ctx, int64(vikunjaID), MaxTaskRunStreams)
	if err != nil {
		return nil, err
	}
	c := Cost(runcost.Of(v))
	return &c, nil
}

// Cost is the TaskCost of t.
func Cost(t runcost.Task) TaskCost {
	c := TaskCost{Status: costStatus(t.Status), CostUsd: optional(t.CostUSD), Tokens: tokens(t.Tokens),
		OmittedRuns: t.Omitted, Runs: make([]RunCost, len(t.Runs))}
	for i, r := range t.Runs {
		rc := RunCost{TaskUID: r.TaskUID, RunName: r.RunName, Runner: optional(r.Runner), Final: r.Final,
			Status: costStatus(r.Status), CostUsd: optional(r.CostUSD), Tokens: tokens(r.Tokens),
			Notes: append([]string{}, r.Notes...), Attempts: make([]AttemptCost, len(r.Attempts)),
			CreatedAt: r.Stream.CreatedAt}
		for j, a := range r.Attempts {
			rc.Attempts[j] = AttemptCost{ID: a.ID, Status: costStatus(a.Status), CostUsd: optional(a.CostUSD),
				Tokens: tokens(a.Tokens), Source: a.Source}
		}
		c.Runs[i] = rc
	}
	return c
}

// costStatus is s's enum value.
func costStatus(s runcost.Status) CostStatus {
	switch s {
	case runcost.StatusComplete:
		return CostStatusComplete
	case runcost.StatusPartial:
		return CostStatusPartial
	}
	return CostStatusUnknown
}

func tokens(t store.UsageTokens) *Tokens {
	return &Tokens{Input: t.Input, Output: t.Output, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite,
		Reasoning: t.Reasoning}
}
