package graph

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/store"
)

// priorityEnum is a stored priority's enum, NORMAL for a view without
// one (every task has one: the store reads a NULL one as normal); an
// error for a value the schema lacks.
func priorityEnum(p store.TaskPriority) (TaskPriority, error) {
	if p == "" {
		return TaskPriorityNormal, nil
	}
	e := TaskPriority(enumName(string(p)))
	if !e.IsValid() {
		return "", fmt.Errorf("unknown priority %q", p)
	}
	return e, nil
}

// storePriority is a priority enum's stored value.
func storePriority(p TaskPriority) store.TaskPriority {
	return store.TaskPriority(strings.ToLower(string(p)))
}

// setPriority sets task id's priority, written at once (no command),
// and answers the task as it then is.
func (r *Resolver) setPriority(ctx context.Context, id ID, p TaskPriority) (*TaskSummary, error) {
	if id <= 0 {
		return nil, ErrBadID
	}
	_, err := r.Store.SetTaskPriority(ctx, int64(id), storePriority(p))
	switch {
	case errors.Is(err, store.ErrNoTask):
		return nil, ErrNoTask
	case errors.Is(err, store.ErrTaskArchived):
		return nil, ErrDescriptionArchived
	case err != nil:
		return nil, err
	}
	v, err := r.Store.TaskView(ctx, int64(id))
	if err != nil {
		return nil, err
	}
	s, err := Summary(v)
	if err != nil {
		return nil, err
	}
	return &s, nil
}
