package lifecycle

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/store"
)

// TaskRows reads a task's row by its Gordon id (store.Store.TaskByKey).
type TaskRows interface {
	TaskByKey(ctx context.Context, vikunjaID int64) (int64, store.TaskRow, error)
}

// rowStatus is the status of the task's row, "" when it has none.
func (e *Executor) rowStatus(ctx context.Context, id int64) (store.TaskStatus, error) {
	_, row, err := e.Tasks.TaskByKey(ctx, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("reading the task row: %w", err)
	}
	return row.Status, nil
}
