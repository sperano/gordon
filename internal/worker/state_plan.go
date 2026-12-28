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

// PlanningReader reads a task's planning for the commands that decide on
// it (store.Store.PlanningStateOf).
type PlanningReader interface {
	PlanningStateOf(ctx context.Context, task int64) (route.PlanningState, error)
}

// errNoPlanning is a planning read with no reader configured.
var errNoPlanning = errors.New("no planning reader")

// readPlanning reads the fresh task's planning; a failed read is
// returned, which retries the command (a planning command, or any other
// that reads it: a start, a close, a complete, a delete, a plan's
// approval). Without a reader, only a planning command (planning) fails
// its read: the others decide as before, reading no open request.
func (s StateReader) readPlanning(ctx context.Context, planning bool, st *route.State) error {
	switch {
	case s.Planning == nil && planning:
		return errNoPlanning
	case s.Planning == nil:
		return nil
	}
	p, err := s.Planning.PlanningStateOf(ctx, st.Task.ID)
	if err != nil {
		return err
	}
	st.Planning = &p
	return nil
}
