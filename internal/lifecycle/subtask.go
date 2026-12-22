package lifecycle

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// subtaskPlan is what a create-subtask action names: its parent, its
// subtask and the create key that finds it again.
type subtaskPlan struct {
	parent int64
	spec   route.SubtaskSpec
	key    string
}

// SubtaskCreateKey is the create key of the subtask a create-subtask
// action of parent (its Gordon id) with command key key creates.
func SubtaskCreateKey(parent int64, key string) string {
	return store.CreateKey(store.CreateSubtask, fmt.Sprintf("%d/%s", parent, key))
}

func subtaskOf(a action.Action) (subtaskPlan, error) {
	parent, err := taskTarget(a)
	if err != nil {
		return subtaskPlan{}, err
	}
	var spec route.SubtaskSpec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil || strings.TrimSpace(spec.Title) == "" || a.Value == "" {
		return subtaskPlan{}, outcome.Permanent(fmt.Errorf("%s needs a key and a titled subtask: %q", a.Kind, a.Detail))
	}
	return subtaskPlan{parent: parent, spec: spec, key: SubtaskCreateKey(parent, a.Value)}, nil
}

// subtaskApplied: Gordon holds the subtask, and the parent lists it as
// one.
func (e *Executor) subtaskApplied(ctx context.Context, a action.Action) (bool, error) {
	p, err := subtaskOf(a)
	if err != nil {
		return false, err
	}
	if err := e.requireGordon(); err != nil {
		return false, err
	}
	id, ok, err := e.Gordon.GordonTaskByCreateKey(ctx, p.key)
	if err != nil || !ok {
		return false, err
	}
	return e.Gordon.HasTaskRelation(ctx, p.parent, store.RelationActionSubtask, id)
}

// createSubtask creates the subtask in Gordon, in its parent's project,
// unless its create key names one already (a retry), then relates it to
// the parent unless it is already one of its subtasks.
func (e *Executor) createSubtask(ctx context.Context, a action.Action) error {
	p, err := subtaskOf(a)
	if err != nil {
		return err
	}
	if err := e.requireGordon(); err != nil {
		return err
	}
	parent, err := e.task(ctx, p.parent)
	if err != nil {
		return err
	}
	id, _, err := e.Gordon.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: p.key, Row: store.TaskRow{
		Project: e.projectName(parent.ProjectID), Title: p.spec.Title, Description: store.FillDescription(p.spec.Description)}})
	if err != nil {
		return err
	}
	_, err = e.Gordon.SetTaskRelation(ctx, p.parent, store.RelationActionSubtask, id, false)
	return err
}
