package worker

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/route"
)

// PlanReader reads a task's plan for a plan command
// (store.Store.PlanStateOf).
type PlanReader interface {
	PlanStateOf(ctx context.Context, task int64, revision int) (route.PlanState, error)
}

// errNoPlans is a plan command's read with no reader configured.
var errNoPlans = errors.New("no plan reader")

// readPlan reads the fresh task's plan and the revision a plan command
// names; a failure leaves it unread, which the router answers with
// retry.
func (s StateReader) readPlan(ctx context.Context, revision int, st *route.State) error {
	if s.Plans == nil {
		return errNoPlans
	}
	p, err := s.Plans.PlanStateOf(ctx, st.Task.ID, revision)
	if err != nil {
		return err
	}
	st.Plan = &p
	return nil
}
