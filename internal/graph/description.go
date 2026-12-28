package graph

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// ErrDescriptionArchived refuses a description edit of an archived task:
// it is read-only.
var ErrDescriptionArchived = errors.New("the task is archived: it is read-only")

// ErrDescriptionLocked refuses a description edit of a task planned or
// out of the backlog: its plan or its run already read it.
var ErrDescriptionLocked = errors.New("the task is planned or started: its description is locked")

// editDescription replaces task id's description with the owner's
// Markdown, written at once (no command), and
// answers the task.
func (r *Resolver) editDescription(ctx context.Context, id int64, description string) (*Task, error) {
	if id <= 0 {
		return nil, ErrBadID
	}
	if err := event.CheckDescription(description); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadCommand, err)
	}
	_, err := r.Store.EditTaskDescription(ctx, id, description, r.Owner)
	switch {
	case errors.Is(err, store.ErrNoTask):
		return nil, ErrNoTask
	case errors.Is(err, store.ErrTaskArchived):
		return nil, ErrDescriptionArchived
	case errors.Is(err, store.ErrDescriptionLocked):
		return nil, ErrDescriptionLocked
	case err != nil:
		return nil, err
	}
	return r.task(ctx, id)
}
