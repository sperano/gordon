package taskflag

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// ModeStore is the part of the store the mode writes use.
type ModeStore interface {
	SetTaskMode(ctx context.Context, target, key string, taskKey int64, mode store.TaskMode, opsTarget string) (bool, error)
	TaskModeOf(ctx context.Context, taskKey int64) (store.TaskMode, string, error)
}

// ModeSetter performs action.SetMode: it sets the target task's row's
// mode and ops target to the action's, unless a later set-mode of the
// task supersedes it (the owner's last command wins). A task without a
// row has nothing to write: the action is done, never retried.
type ModeSetter struct {
	Store ModeStore
}

// Execute sets the target task's mode.
func (c ModeSetter) Execute(ctx context.Context, a action.Action) error {
	id, mode, target, err := parseMode(a)
	if err != nil {
		return err
	}
	if _, err := c.Store.SetTaskMode(ctx, string(a.Target), a.Key, id, mode, target); err != nil {
		return fmt.Errorf("set mode of task %d: %w", id, err)
	}
	return nil
}

// Recover reports the write applied when the target task's row has the
// action's mode and target, or when the task has no row (nothing to
// write).
func (c ModeSetter) Recover(ctx context.Context, a action.Action) (bool, error) {
	id, want, wantTarget, err := parseMode(a)
	if err != nil {
		return false, err
	}
	mode, target, err := c.Store.TaskModeOf(ctx, id)
	switch {
	case errors.Is(err, store.ErrNoTaskRow):
		return true, nil
	case err != nil:
		return false, err
	}
	return mode == want && target == wantTarget, nil
}

// parseMode is the task id, the mode and the ops target of a set-mode
// action (route.ModeValue).
func parseMode(a action.Action) (int64, store.TaskMode, string, error) {
	raw, ok := strings.CutPrefix(string(a.Target), action.TaskPrefix)
	id, err := strconv.ParseInt(raw, 10, 64)
	mode, target := route.ParseModeValue(a.Value)
	valid := mode == event.SetModeDo && target == "" ||
		mode == event.SetModeOps && slices.Contains(profile.OpsTargets, profile.OpsTarget(target))
	if a.Kind != action.SetMode || !ok || err != nil || id <= 0 || !valid {
		return 0, "", "", outcome.Permanent(fmt.Errorf("malformed mode set: %s %s %q", a.Kind, a.Target, a.Value))
	}
	return id, store.TaskMode(mode), target, nil
}
