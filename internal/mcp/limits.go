package mcp

import (
	"context"
	"errors"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// budgetOf is the budget of ctx's call's writes: an ask token's
// (withAnyTask) counts apart from every other token's.
func budgetOf(ctx context.Context) store.AgentBudget {
	if readsAnyTask(ctx) {
		return store.AskBudget
	}
	return store.RunBudget
}

// limitRefusal refuses a write past an agent command limit (err is
// store.ErrAgentCommandLimit), naming the limit reached and when room
// for one more frees up.
func limitRefusal(err error) *toolError {
	var le *store.AgentLimitError
	if !errors.As(err, &le) {
		return fail(ResultRefused, "an agent command limit is reached, retry later")
	}
	return fail(ResultRefused, "the %s limit of %d %s within %s is reached; room frees up at %s, retry then",
		le.Budget, le.Max, le.Limit, store.AgentCommandWindow, le.FreesAt.UTC().Format(time.RFC3339))
}
