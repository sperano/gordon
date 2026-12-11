package worker

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TaskRefs resolves the task an agent branch names to its task key
// (store.Store.ResolveTask): the Vikunja id, or the Gordon id of a
// Gordon-only task; 0 when no task row has a kelos/task-<id> branch's
// Gordon id.
type TaskRefs interface {
	ResolveTask(ctx context.Context, ref run.TaskRef) (int64, error)
}

// errNoTaskRefs is a kelos/task-<id> branch read with no resolver
// configured.
var errNoTaskRefs = errors.New("no task ref resolver")

// resolveTask is the Vikunja id of the task ref names: a Vikunja ref's
// own, a Gordon ref's through Refs; 0 for the zero ref.
func (s StateReader) resolveTask(ctx context.Context, ref run.TaskRef) (int64, error) {
	if !ref.Gordon {
		return ref.ID, nil
	}
	if s.Refs == nil {
		return 0, errNoTaskRefs
	}
	return s.Refs.ResolveTask(ctx, ref)
}

// readRefTask reads the fresh task an agent branch names, with the
// Gordon id a kelos/task-<id> branch names (event.Task.GordonID, which
// the router matches the branch against). A Gordon id no task with a
// Vikunja id has is an error: the decision is retried.
func (s StateReader) readRefTask(ctx context.Context, ref run.TaskRef) (event.Task, error) {
	id, err := s.resolveTask(ctx, ref)
	if err != nil {
		return event.Task{}, err
	}
	if id == 0 {
		return event.Task{}, fmt.Errorf("no task with a Vikunja id has Gordon id %d", ref.ID)
	}
	t, err := s.Tasks.Task(ctx, id)
	if err == nil && ref.Gordon {
		t.GordonID = ref.ID
	}
	return t, err
}

// readTask reads the task need names: its Vikunja task, else the task
// its agent branch names.
func (s StateReader) readTask(ctx context.Context, need route.Reads) (event.Task, error) {
	if need.Task != 0 {
		return s.Tasks.Task(ctx, need.Task)
	}
	return s.readRefTask(ctx, need.Branch)
}
