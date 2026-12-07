// Package taskflag writes the task flags Gordon itself changes in its
// store: the suggestions cap turning a task's fix-suggestions flag off.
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
	ClearFixSuggestions(ctx context.Context, vikunjaID int64) error
	FixSuggestionsCleared(ctx context.Context, vikunjaID int64) (bool, error)
}

// SuggestionsClearer performs action.ClearFixSuggestions: it turns the
// target task's fix-suggestions flag off. The write is idempotent, so a
// repeat is harmless; a task without a row yet (store.ErrNoTaskRow) is
// retried until the task sync creates it.
type SuggestionsClearer struct {
	Store Store
}

// Execute turns the target task's flag off.
func (c SuggestionsClearer) Execute(ctx context.Context, a action.Action) error {
	id, err := target(a)
	if err != nil {
		return err
	}
	if err := c.Store.ClearFixSuggestions(ctx, id); err != nil {
		return fmt.Errorf("clear fix suggestions of task %d: %w", id, err)
	}
	return nil
}

// Recover reports the write applied when the target task's flag is off;
// a task without a row has had nothing written.
func (c SuggestionsClearer) Recover(ctx context.Context, a action.Action) (bool, error) {
	id, err := target(a)
	if err != nil {
		return false, err
	}
	cleared, err := c.Store.FixSuggestionsCleared(ctx, id)
	if errors.Is(err, store.ErrNoTaskRow) {
		return false, nil
	}
	return cleared, err
}

// target is the Vikunja task id of a clear-fix-suggestions action.
func target(a action.Action) (int64, error) {
	raw, ok := strings.CutPrefix(string(a.Target), vikunjaTaskPrefix)
	id, err := strconv.ParseInt(raw, 10, 64)
	if a.Kind != action.ClearFixSuggestions || !ok || err != nil || id <= 0 {
		return 0, worker.Permanent(fmt.Errorf("not a fix-suggestions clear: %s %s", a.Kind, a.Target))
	}
	return id, nil
}
