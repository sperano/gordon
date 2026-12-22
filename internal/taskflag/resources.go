package taskflag

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
)

// ResourceStore is the part of the store the resources writes use.
type ResourceStore interface {
	SetResources(ctx context.Context, target, key string, taskID int64, r route.Resources) (bool, error)
	TaskResources(ctx context.Context, taskID int64) (route.Resources, error)
}

// ResourcesSetter performs action.SetResources: it sets the target
// task's row's cores and memory choices to the action's, unless a later
// set-resources of the task supersedes it (the owner's last command
// wins). A task without a row has nothing to write: the action is done,
// never retried.
type ResourcesSetter struct {
	Store ResourceStore
}

// Execute sets the target task's choices.
func (c ResourcesSetter) Execute(ctx context.Context, a action.Action) error {
	id, r, err := parseResources(a)
	if err != nil {
		return err
	}
	if _, err := c.Store.SetResources(ctx, string(a.Target), a.Key, id, r); err != nil {
		return fmt.Errorf("set resources of task %d: %w", id, err)
	}
	return nil
}

// Recover reports the write applied when the target task's row has the
// action's cores and memory choices (a task without a row reads none).
// It compares only those: the row's account, which create-task or
// set-account sets, is not this action's.
func (c ResourcesSetter) Recover(ctx context.Context, a action.Action) (bool, error) {
	id, want, err := parseResources(a)
	if err != nil {
		return false, err
	}
	got, err := c.Store.TaskResources(ctx, id)
	if err != nil {
		return false, err
	}
	return got.Sizes() == want, nil
}

// parseResources is the task id and the choices of a
// set-resources action.
func parseResources(a action.Action) (int64, route.Resources, error) {
	raw, ok := strings.CutPrefix(string(a.Target), action.TaskPrefix)
	id, err := strconv.ParseInt(raw, 10, 64)
	var r event.CommandResources
	bad := json.Unmarshal([]byte(a.Detail), &r)
	if a.Kind != action.SetResources || !ok || err != nil || id <= 0 || bad != nil {
		return 0, route.Resources{}, outcome.Permanent(fmt.Errorf("malformed resources set: %s %s %q", a.Kind, a.Target,
			a.Detail))
	}
	return id, route.Resources{Cores: r.Cores, Memory: r.Memory}, nil
}
