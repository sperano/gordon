package taskflag

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
)

// AccountStore is the part of the store the account writes use.
type AccountStore interface {
	SetAccount(ctx context.Context, target, key string, taskID int64, account string) (bool, error)
	TaskAccount(ctx context.Context, taskID int64) (string, error)
}

// AccountSetter performs action.SetAccount: it sets the target task's
// row's account choice to the action's Value, unless a later set-account
// of the task supersedes it (the owner's last command wins). A task
// without a row has nothing to write: the action is done, never retried.
type AccountSetter struct {
	Store AccountStore
}

// Execute sets the target task's account choice.
func (c AccountSetter) Execute(ctx context.Context, a action.Action) error {
	id, err := accountTask(a)
	if err != nil {
		return err
	}
	if _, err := c.Store.SetAccount(ctx, string(a.Target), a.Key, id, a.Value); err != nil {
		return fmt.Errorf("set account of task %d: %w", id, err)
	}
	return nil
}

// Recover reports the write applied when the target task's row has the
// action's account choice (a task without a row reads none).
func (c AccountSetter) Recover(ctx context.Context, a action.Action) (bool, error) {
	id, err := accountTask(a)
	if err != nil {
		return false, err
	}
	got, err := c.Store.TaskAccount(ctx, id)
	if err != nil {
		return false, err
	}
	return got == a.Value, nil
}

// accountTask is the task id of a set-account action.
func accountTask(a action.Action) (int64, error) {
	raw, ok := strings.CutPrefix(string(a.Target), action.TaskPrefix)
	id, err := strconv.ParseInt(raw, 10, 64)
	if a.Kind != action.SetAccount || !ok || err != nil || id <= 0 {
		return 0, outcome.Permanent(fmt.Errorf("malformed account set: %s %s %q", a.Kind, a.Target, a.Value))
	}
	return id, nil
}
