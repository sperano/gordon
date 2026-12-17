package worker

import (
	"context"

	"github.com/sperano/gordon/internal/route"
)

// TaskResourceReader reads a task row's cores and memory choices
// (store.Store.TaskResources).
type TaskResourceReader interface {
	TaskResources(ctx context.Context, vikunjaID int64) (route.Resources, error)
}

// readTaskResources reads the fresh task's row's cores and memory
// choices, which its runs take before the configured defaults; a
// failure leaves them unread and fails the read, so the decision is
// retried rather than run on the defaults alone.
func (s StateReader) readTaskResources(ctx context.Context, st *route.State) error {
	r, err := s.Resources.TaskResources(ctx, st.Task.ID)
	if err != nil {
		return err
	}
	st.TaskResources = &r
	return nil
}
