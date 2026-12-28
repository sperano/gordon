package taskflag

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// EditStore is the part of the store the edit writes use.
type EditStore interface {
	EditTask(ctx context.Context, target, key string, taskID int64, e route.TaskEdit) error
	TaskEdited(ctx context.Context, target, key string, taskID int64, e route.TaskEdit) (bool, error)
}

// TaskEditor performs action.EditTask: it writes the fields of the
// target task's row the action's edit sets, each unless a later
// edit-task of the task sets it too (the agent's last edit wins). A task
// without a row has nothing to write: the action is done, never retried.
type TaskEditor struct {
	Store EditStore
}

// Execute writes the edit.
func (c TaskEditor) Execute(ctx context.Context, a action.Action) error {
	id, e, err := parseEdit(a)
	if err != nil {
		return err
	}
	if err := c.Store.EditTask(ctx, string(a.Target), a.Key, id, e); err != nil {
		return fmt.Errorf("edit task %d: %w", id, err)
	}
	return nil
}

// Recover reports the write applied when the target task's row has
// every field of the edit no later edit sets, or when the task has no
// row (nothing to write).
func (c TaskEditor) Recover(ctx context.Context, a action.Action) (bool, error) {
	id, e, err := parseEdit(a)
	if err != nil {
		return false, err
	}
	applied, err := c.Store.TaskEdited(ctx, string(a.Target), a.Key, id, e)
	if errors.Is(err, store.ErrNoTaskRow) {
		return true, nil
	}
	return applied, err
}

// parseEdit is the task id and the edit of an edit-task action.
func parseEdit(a action.Action) (int64, route.TaskEdit, error) {
	raw, ok := strings.CutPrefix(string(a.Target), action.TaskPrefix)
	id, err := strconv.ParseInt(raw, 10, 64)
	var e route.TaskEdit
	bad := json.Unmarshal([]byte(a.Detail), &e)
	if a.Kind != action.EditTask || !ok || err != nil || id <= 0 || bad != nil || e.Empty() {
		return 0, route.TaskEdit{}, outcome.Permanent(fmt.Errorf("malformed task edit: %s %s %q", a.Kind, a.Target,
			a.Detail))
	}
	return id, e, nil
}
