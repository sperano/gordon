package worker

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TaskRefs resolves the task an agent branch names by its Gordon id to
// its ledger key (store.Store.ResolveTask): 0 when no task row has it.
type TaskRefs interface {
	ResolveTask(ctx context.Context, ref run.TaskRef) (int64, error)
}

// errNoTaskRefs is a kelos/task-<id> branch read with no resolver
// configured.
var errNoTaskRefs = errors.New("no task ref resolver")

// resolveTask is the ledger key of the task ref names, through Refs; 0
// for the zero ref.
func (s StateReader) resolveTask(ctx context.Context, ref run.TaskRef) (int64, error) {
	if ref.ID == 0 {
		return 0, nil
	}
	if s.Refs == nil {
		return 0, errNoTaskRefs
	}
	return s.Refs.ResolveTask(ctx, ref)
}

// readRefTask reads the fresh task an agent branch names, with the
// Gordon id the branch names (event.Task.GordonID, which the router
// matches the branch against). A Gordon id no task row has is an error:
// the decision is retried.
func (s StateReader) readRefTask(ctx context.Context, ref run.TaskRef) (event.Task, error) {
	id, err := s.resolveTask(ctx, ref)
	if err != nil {
		return event.Task{}, err
	}
	if id == 0 {
		return event.Task{}, fmt.Errorf("no task has Gordon id %d", ref.ID)
	}
	t, err := s.Tasks.Task(ctx, id)
	if err == nil {
		t.GordonID = ref.ID
	}
	return t, err
}

// readTask reads the task need names: by its ledger key, else the task
// its agent branch names.
func (s StateReader) readTask(ctx context.Context, need route.Reads) (event.Task, error) {
	if need.Task != 0 {
		return s.Tasks.Task(ctx, need.Task)
	}
	return s.readRefTask(ctx, need.Branch)
}
