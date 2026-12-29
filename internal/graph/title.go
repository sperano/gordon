package graph

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// ErrTitleMultiline refuses a title holding a line break: a title is one
// line.
var ErrTitleMultiline = errors.New("title must be one line")

// editTitle replaces task id's title with the owner's title, its
// surrounding spaces trimmed, written at once (no command), and answers
// the task.
func (r *Resolver) editTitle(ctx context.Context, id int64, title string) (*Task, error) {
	if id <= 0 {
		return nil, ErrBadID
	}
	title = strings.TrimSpace(title)
	if err := event.CheckText("title", title, event.MaxSubtaskTitle); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadCommand, err)
	}
	if strings.ContainsAny(title, "\r\n") {
		return nil, fmt.Errorf("%w: %w", ErrBadCommand, ErrTitleMultiline)
	}
	_, err := r.Store.EditTaskTitle(ctx, id, title, r.Owner)
	switch {
	case errors.Is(err, store.ErrNoTask):
		return nil, ErrNoTask
	case errors.Is(err, store.ErrTaskArchived):
		return nil, ErrDescriptionArchived
	case err != nil:
		return nil, err
	}
	return r.task(ctx, id)
}
