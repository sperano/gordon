// Package taskflag writes the task settings Gordon keeps in its store
// and not in Vikunja: the owner's fix-suggestions flag and the task's
// cores and memory choices.
package taskflag

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// vikunjaTaskPrefix starts an action.VikunjaTask target.
const vikunjaTaskPrefix = "vikunja/task/"

// Store is the part of the store the flag writes use.
type Store interface {
	SetFixSuggestions(ctx context.Context, vikunjaID int64, on bool) error
	FixSuggestions(ctx context.Context, vikunjaID int64) (bool, error)
}

// SuggestionsSetter performs action.SetFixSuggestions: it sets the
// target task's fix-suggestions flag to the action's value. The write is
// idempotent, so a repeat is harmless. A task without a row
// (store.ErrNoTaskRow) has no flag to set: the action is done, a no-op,
// never retried.
type SuggestionsSetter struct {
	Store Store
}

// Execute sets the target task's flag.
func (c SuggestionsSetter) Execute(ctx context.Context, a action.Action) error {
	id, on, err := parse(a)
	if err != nil {
		return err
	}
	err = c.Store.SetFixSuggestions(ctx, id, on)
	if err != nil && !errors.Is(err, store.ErrNoTaskRow) {
		return fmt.Errorf("set fix suggestions of task %d: %w", id, err)
	}
	return nil
}

// Recover reports the write applied when the target task's flag has the
// action's value, or when the task has no row (nothing to write).
func (c SuggestionsSetter) Recover(ctx context.Context, a action.Action) (bool, error) {
	id, want, err := parse(a)
	if err != nil {
		return false, err
	}
	on, err := c.Store.FixSuggestions(ctx, id)
	switch {
	case errors.Is(err, store.ErrNoTaskRow):
		return true, nil
	case err != nil:
		return false, err
	}
	return on == want, nil
}

// parse is the Vikunja task id and the value of a set-fix-suggestions
// action.
func parse(a action.Action) (int64, bool, error) {
	raw, ok := strings.CutPrefix(string(a.Target), vikunjaTaskPrefix)
	id, err := strconv.ParseInt(raw, 10, 64)
	valid := a.Value == action.FlagOn || a.Value == action.FlagOff
	if a.Kind != action.SetFixSuggestions || !ok || err != nil || id <= 0 || !valid {
		return 0, false, worker.Permanent(fmt.Errorf("not a fix-suggestions set: %s %s %q", a.Kind, a.Target,
			a.Value))
	}
	return id, a.Value == action.FlagOn, nil
}
