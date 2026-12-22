package lifecycle

import (
	"context"
	"fmt"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
)

// overlapText is a sibling pull request notice's text: a pr-overlap
// notice names both subtasks, a merge-held one the earlier subtask. A
// detail naming no task is refused for good.
func (e *Executor) overlapText(ctx context.Context, a action.Action) (string, error) {
	if a.Value == notice.MergeHeld {
		h, err := notice.ParseHeld(a.Detail)
		if err != nil {
			return "", outcome.Permanent(err)
		}
		earlier, err := e.eventTaskOf(ctx, h.Earlier)
		return e.chain().HeldText(h.SHA, earlier), err
	}
	p, err := notice.ParsePair(a.Detail)
	if err != nil {
		return "", outcome.Permanent(err)
	}
	earlier, err := e.eventTaskOf(ctx, p.Earlier)
	if err != nil {
		return "", err
	}
	later, err := e.eventTaskOf(ctx, p.Later)
	return e.chain().OverlapText(earlier, later), err
}

func (e *Executor) eventTaskOf(ctx context.Context, id int64) (event.Task, error) {
	t, err := e.task(ctx, id)
	if err != nil {
		return event.Task{}, fmt.Errorf("task %d: %w", id, err)
	}
	return eventTask(t), nil
}
