package lifecycle

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/store"
)

// TaskRows reads a task's row by its Gordon id (store.Store.TaskByID).
type TaskRows interface {
	TaskByID(ctx context.Context, id int64) (store.TaskRow, error)
}

// rowStatus is the status of the task's row, "" when it has none.
func (e *Executor) rowStatus(ctx context.Context, id int64) (store.TaskStatus, error) {
	row, err := e.Tasks.TaskByID(ctx, id)
	switch {
	case errors.Is(err, store.ErrNoTask):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("reading the task row: %w", err)
	}
	return row.Status, nil
}
