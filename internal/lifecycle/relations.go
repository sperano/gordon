package lifecycle

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/worker"
)

// relation is a set-relation action's target task, Vikunja relation kind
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
		return relation{}, worker.Permanent(fmt.Errorf("set-relation value %q", a.Value))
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
	if gordon, err := e.gordonRelation(ctx, r); err != nil || gordon {
		if err != nil {
			return false, err
		}
		has, err := e.Gordon.HasKeyedRelation(ctx, r.task, r.kind, r.other)
		return err == nil && has != r.remove, err
	}
	t, err := e.task(ctx, r.task)
	if err != nil {
		return false, err
	}
	has := slices.ContainsFunc(t.RelatedTasks[r.kind], func(o Related) bool { return o.ID == r.other })
	return has != r.remove, nil
}

func (e *Executor) setRelation(ctx context.Context, a action.Action) error {
	r, err := relationOf(a)
	if err != nil {
		return err
	}
	if gordon, err := e.gordonRelation(ctx, r); err != nil || gordon {
		if err != nil {
			return err
		}
		_, err = e.Gordon.SetKeyedRelation(ctx, r.task, r.kind, r.other, r.remove)
		return err
	}
	if r.remove {
		return e.W.RemoveRelation(ctx, r.task, r.other, r.kind)
	}
	return e.W.AddRelation(ctx, r.task, r.other, r.kind)
}

// gordonRelation reports a relation with a Gordon-only task on either
// side: Vikunja holds no such relation, Gordon's relations alone do.
func (e *Executor) gordonRelation(ctx context.Context, r relation) (bool, error) {
	for _, id := range []int64{r.task, r.other} {
		if only, err := e.gordonOnly(ctx, id); err != nil || only {
			return only, err
		}
	}
	return false, nil
}

// AddRelation relates task to other as Vikunja's relation kind says
// (Vikunja creates with PUT, and adds the inverse relation itself).
func (w *Writer) AddRelation(ctx context.Context, task, other int64, kind string) error {
	body := map[string]any{"other_task_id": other, "relation_kind": kind}
	return w.do(ctx, http.MethodPut, fmt.Sprintf("/tasks/%d/relations", task), nil, body, nil)
}

// RemoveRelation deletes task's relation of kind to other; one already
// gone is removed.
func (w *Writer) RemoveRelation(ctx context.Context, task, other int64, kind string) error {
	path := fmt.Sprintf("/tasks/%d/relations/%s/%d", task, url.PathEscape(kind), other)
	err := w.do(ctx, http.MethodDelete, path, nil, nil, nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// LabelIDBy is the id of the label titled exactly title that creator
// created, among those the token sees.
func (w *Writer) LabelIDBy(ctx context.Context, title, creator string) (int64, bool, error) {
	return find(ctx, w, "/labels", title,
		func(l Label) (int64, bool) { return l.ID, l.Title == title && l.CreatedBy.Username == creator },
		func(l Label) int64 { return l.ID })
}

// hasLabelBy reports whether t carries a label titled title that creator
// created.
func hasLabelBy(t Task, title, creator string) bool {
	return slices.ContainsFunc(t.Labels, func(l Label) bool { return l.Title == title && l.CreatedBy.Username == creator })
}

// trustedLabelID is the id of the label titled title as the trusted
// auto-merge label creator made it.
func (e *Executor) trustedLabelID(ctx context.Context, title string) (int64, error) {
	creator := e.Policy.AutoMergeLabelCreator
	if creator == "" {
		return 0, worker.Permanent(fmt.Errorf("no trusted creator configured for label %q", title))
	}
	label, ok, err := e.W.LabelIDBy(ctx, title, creator)
	switch {
	case err != nil:
		return 0, err
	case !ok:
		return 0, worker.Permanent(fmt.Errorf("no label titled %q by %q visible to Gordon", title, creator))
	}
	return label, nil
}
