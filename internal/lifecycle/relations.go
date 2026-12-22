package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// relation is a set-relation action's target task, legacy relation kind
// and other task, and whether it removes the relation.
type relation struct {
	task, other int64
	kind        string
	remove      bool
}

// relationOf parses a set-relation action (route.RelationValue).
func relationOf(a action.Action) (relation, error) {
	id, err := taskTarget(a)
	if err != nil {
		return relation{}, err
	}
	kind, other, ok := strings.Cut(a.Value, ":")
	n, perr := strconv.ParseInt(other, 10, 64)
	if !ok || kind == "" || perr != nil || n <= 0 {
		return relation{}, outcome.Permanent(fmt.Errorf("set-relation value %q", a.Value))
	}
	return relation{task: id, other: n, kind: kind, remove: a.Detail == route.DetailRemove}, nil
}

// relationApplied: the task already relates to the other task as asked
// (or no longer does, for a removal).
func (e *Executor) relationApplied(ctx context.Context, a action.Action) (bool, error) {
	r, err := relationOf(a)
	if err != nil {
		return false, err
	}
	if err := e.requireGordon(); err != nil {
		return false, err
	}
	has, err := e.Gordon.HasTaskRelation(ctx, r.task, r.kind, r.other)
	return err == nil && has != r.remove, err
}

func (e *Executor) setRelation(ctx context.Context, a action.Action) error {
	r, err := relationOf(a)
	if err != nil {
		return err
	}
	_, err = e.Gordon.SetTaskRelation(ctx, r.task, r.kind, r.other, r.remove)
	if errors.Is(err, store.ErrNoTask) {
		// No retry finds a task that is not there.
		return outcome.Permanent(err)
	}
	return err
}

// hasLabelBy reports whether t carries a label titled title that creator
// created.
func hasLabelBy(t Task, title, creator string) bool {
	return slices.ContainsFunc(t.Labels, func(l Label) bool { return l.Title == title && l.CreatedBy.Username == creator })
}
