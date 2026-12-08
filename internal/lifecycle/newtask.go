package lifecycle

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/worker"
)

// taskMarkPrefix starts a created task's mark: gordon:task=<project>/<key>,
// the last line of its description, as a subtask's.
const taskMarkPrefix = "gordon:task="

// TaskMark is the mark of the task a create-task action in project with
// command key key creates.
func TaskMark(project int64, key string) string {
	return fmt.Sprintf("%s%d/%s", taskMarkPrefix, project, key)
}

// newTaskOf is the project a create-task action names and its plan: a
// subtask's plan with no parent, marked with TaskMark.
func newTaskOf(a action.Action) (int64, subtaskPlan, error) {
	kind, project, err := target(a)
	if err == nil && kind != "project" {
		err = worker.Permanent(fmt.Errorf("%s needs a project target: %s", a.Kind, a.Target))
	}
	if err != nil {
		return 0, subtaskPlan{}, err
	}
	var spec route.SubtaskSpec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil || strings.TrimSpace(spec.Title) == "" || a.Value == "" {
		return 0, subtaskPlan{}, worker.Permanent(fmt.Errorf("%s needs a key and a titled task: %q", a.Kind, a.Detail))
	}
	return project, subtaskPlan{spec: spec, mark: TaskMark(project, a.Value)}, nil
}

// newTaskApplied: Gordon's user created the task, marked, in the
// project (done since or not).
func (e *Executor) newTaskApplied(ctx context.Context, a action.Action) (bool, error) {
	project, p, err := newTaskOf(a)
	if err != nil {
		return false, err
	}
	id, err := e.findSubtask(ctx, project, p)
	return id != 0, err
}

// createNewTask finds or creates the task under the project's lock: two
// attempts never create two.
func (e *Executor) createNewTask(ctx context.Context, a action.Action) error {
	project, p, err := newTaskOf(a)
	if err != nil {
		return err
	}
	_, err = e.ensureSubtask(ctx, a, project, p)
	return err
}
