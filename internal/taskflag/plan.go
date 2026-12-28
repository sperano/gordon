package taskflag

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// PlanStore is the part of the store the plan writes use.
type PlanStore interface {
	ApplyPlan(ctx context.Context, task int64, revision int, apply route.PlanApply, by string) (bool, error)
	PlanApplied(ctx context.Context, task int64, revision int) (bool, error)
}

// PlanApplier performs action.ApplyPlan: the target task adopts its
// approved revision's title and brief, as an edit by By (the owner, who
// approved it), its row takes a one-task plan's resolved choices, and
// Gordon's own start of it is queued, all once (store.Store.ApplyPlan).
// A revision the task's plan never approved fails for good.
type PlanApplier struct {
	Store PlanStore
	By    string
}

// Execute applies the plan unless it was applied already.
func (p PlanApplier) Execute(ctx context.Context, a action.Action) error {
	task, revision, apply, err := parsePlan(a)
	if err != nil {
		return err
	}
	_, err = p.Store.ApplyPlan(ctx, task, revision, apply, p.By)
	if errors.Is(err, store.ErrNoPlanApproval) {
		return outcome.Permanent(err)
	}
	if err != nil {
		return fmt.Errorf("apply plan revision %d of task %d: %w", revision, task, err)
	}
	return nil
}

// Recover reports the write applied once the approval is: its title,
// brief, choices and start were written in one transaction.
func (p PlanApplier) Recover(ctx context.Context, a action.Action) (bool, error) {
	task, revision, _, err := parsePlan(a)
	if err != nil {
		return false, err
	}
	return p.Store.PlanApplied(ctx, task, revision)
}

// parsePlan is the task, the revision and the plan of an apply-plan
// action.
func parsePlan(a action.Action) (int64, int, route.PlanApply, error) {
	raw, ok := strings.CutPrefix(string(a.Target), action.TaskPrefix)
	task, terr := strconv.ParseInt(raw, 10, 64)
	revision, rerr := strconv.Atoi(a.Value)
	var apply route.PlanApply
	bad := json.Unmarshal([]byte(a.Detail), &apply)
	if a.Kind != action.ApplyPlan || !ok || terr != nil || task <= 0 || rerr != nil || revision <= 0 || bad != nil ||
		strings.TrimSpace(apply.Title) == "" {
		return 0, 0, route.PlanApply{}, outcome.Permanent(fmt.Errorf("malformed plan apply: %s %s %s %q", a.Kind,
			a.Target, a.Value, a.Detail))
	}
	return task, revision, apply, nil
}
