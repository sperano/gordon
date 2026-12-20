package worker

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/route"
)

// LatestRuns reads a task's latest run a restart restarts
// (store.Store.LatestRun).
type LatestRuns interface {
	LatestRun(ctx context.Context, task, gordonID int64) (route.LatestRun, error)
}

// errNoLatestRuns is a restart's read with no reader configured.
var errNoLatestRuns = errors.New("no latest run reader")

// readLatestRun reads the fresh task's latest run for a restart; a
// failure leaves it unread, which the router answers with retry.
func (s StateReader) readLatestRun(ctx context.Context, st *route.State) error {
	if s.Latest == nil {
		return errNoLatestRuns
	}
	last, err := s.Latest.LatestRun(ctx, st.Task.ID, st.Task.GordonID)
	if err != nil {
		return err
	}
	st.LatestRun = &last
	return nil
}
