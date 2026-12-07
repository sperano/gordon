package lifecycle

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/worker"
)

// subtaskMarkPrefix starts a subtask's mark: gordon:subtask=<parent>/<key>,
// the last line of its description.
const subtaskMarkPrefix = "gordon:subtask="

// relationSubtask is Vikunja's relation kind of a task's subtasks.
const relationSubtask = "subtask"

// SubtaskMark is the mark of the subtask a create-subtask action of
// parent with command key key creates.
func SubtaskMark(parent int64, key string) string {
	return fmt.Sprintf("%s%d/%s", subtaskMarkPrefix, parent, key)
}

// subtaskPlan is what a create-subtask action names; a create-task's
// (newTaskOf) is one with no parent.
type subtaskPlan struct {
	parent int64
	spec   route.SubtaskSpec
	mark   string
}

func subtaskOf(a action.Action) (subtaskPlan, error) {
	parent, err := taskTarget(a)
	if err != nil {
		return subtaskPlan{}, err
	}
	var spec route.SubtaskSpec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil || strings.TrimSpace(spec.Title) == "" || a.Value == "" {
		return subtaskPlan{}, worker.Permanent(fmt.Errorf("%s needs a key and a titled subtask: %q", a.Kind, a.Detail))
	}
	return subtaskPlan{parent: parent, spec: spec, mark: SubtaskMark(parent, a.Value)}, nil
}

// markLine is the mark's paragraph, the description's last line.
func (p subtaskPlan) markLine() string {
	return "<p><code>" + html.EscapeString(p.mark) + "</code></p>"
}

// description is the subtask's description: the agent's, then the mark.
func (p subtaskPlan) description() string {
	return p.spec.Description + "\n" + p.markLine()
}

// hasMark: description ends with the plan's mark line, whole. Neither a
// key that only starts another key's mark nor the mark quoted in the
// agent's text above it counts.
func (p subtaskPlan) hasMark(description string) bool {
	return strings.HasSuffix(strings.TrimSpace(description), p.markLine())
}

// findSubtask returns the task Gordon's user created in the parent's
// project carrying the plan's mark, done or not (0 when none): Vikunja's
// search by its title finds the candidates, the author and the mark
// decide.
func (e *Executor) findSubtask(ctx context.Context, project int64, p subtaskPlan) (int64, error) {
	for _, done := range []bool{false, true} {
		var found int64
		err := e.W.SearchProjectTasks(ctx, project, done, p.spec.Title, func(t Task) bool {
			if t.CreatedBy.Username == e.Policy.VikunjaServiceUser && p.hasMark(t.Description) {
				found = t.ID
			}
			return found != 0
		})
		if err != nil || found != 0 {
			return found, err
		}
	}
	return 0, nil
}

// subtaskApplied: the subtask exists and the parent lists it as one.
func (e *Executor) subtaskApplied(ctx context.Context, a action.Action) (bool, error) {
	p, err := subtaskOf(a)
	if err != nil {
		return false, err
	}
	parent, err := e.W.Task(ctx, p.parent)
	if err != nil {
		return false, err
	}
	id, err := e.findSubtask(ctx, parent.ProjectID, p)
	if err != nil || id == 0 {
		return false, err
	}
	return isSubtask(parent, id), nil
}

func isSubtask(parent Task, id int64) bool {
	return slices.ContainsFunc(parent.RelatedTasks[relationSubtask], func(o Related) bool { return o.ID == id })
}

// createSubtask finds or creates the subtask under the parent's lock (two
// attempts never create two), then relates it to the parent unless it is
// already one of its subtasks.
func (e *Executor) createSubtask(ctx context.Context, a action.Action) error {
	p, err := subtaskOf(a)
	if err != nil {
		return err
	}
	parent, err := e.W.Task(ctx, p.parent)
	if err != nil {
		return err
	}
	id, err := e.ensureSubtask(ctx, a, parent.ProjectID, p)
	if err != nil || isSubtask(parent, id) {
		return err
	}
	return e.W.AddRelation(ctx, p.parent, id, relationSubtask)
}

func (e *Executor) ensureSubtask(ctx context.Context, a action.Action, project int64, p subtaskPlan) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	var id int64
	err := e.Lock.WithTargetLock(ctx, string(a.Target), func(ctx context.Context) error {
		var err error
		if id, err = e.findSubtask(ctx, project, p); err != nil || id != 0 {
			return err
		}
		t, err := e.W.CreateTask(ctx, project, p.spec.Title, p.description(), 0)
		id = t.ID
		return err
	})
	return id, err
}
