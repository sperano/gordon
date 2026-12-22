package submit

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
)

// errRunTaskLive refuses to delete a Task that has not finished: a
// restart deletes only the failed Task it restarts.
var errRunTaskLive = errors.New("the Task has not finished")

// RunTaskDeleter deletes the finished Kelos Task of a run a restart
// command restarts (action.DeleteRunTask), as the owner's
// `kubectl delete task` did: only the generation of the action's inbox
// row (dispatch.InboxAnnotation), finished, and by its UID, so a Task
// created again under the name since it was read is never deleted. It
// cancels nothing: the run is finished already, so neither the observer
// nor the run's status takes the deletion for a cancel.
type RunTaskDeleter struct {
	Kelos Deleter
}

// runTask is the Task name and inbox row a DeleteRunTask action names.
func runTask(a action.Action) (string, string, error) {
	rest, ok := strings.CutPrefix(string(a.Target), "kelos/")
	ns, name, found := strings.Cut(rest, "/")
	_, err := strconv.ParseInt(a.Value, 10, 64)
	if a.Kind != action.DeleteRunTask || !ok || !found || ns == "" || name == "" || strings.Contains(name, "/") ||
		err != nil {
		return "", "", outcome.Permanent(fmt.Errorf("malformed run Task deletion: %s %s %s", a.Kind, a.Target, a.Value))
	}
	return name, a.Value, nil
}

// Execute deletes the Task; one gone, or of another generation (the
// failed one is gone, and a Task of the name was created since), is
// done. A Task of the generation not finished is refused for good.
func (d *RunTaskDeleter) Execute(ctx context.Context, a action.Action) error {
	name, inbox, err := runTask(a)
	if err != nil {
		return err
	}
	t, _, err := d.Kelos.Get(ctx, name)
	switch {
	case kelos.IsNotFound(err):
		return nil
	case err != nil:
		return refusedPermanent(err)
	case t.Metadata.Annotations[dispatch.InboxAnnotation] != inbox:
		return nil
	case !t.Finished():
		return outcome.Permanent(fmt.Errorf("delete %s: %w", name, errRunTaskLive))
	}
	err = d.Kelos.Delete(ctx, name, t.Metadata.UID)
	switch {
	case err == nil, kelos.IsNotFound(err):
		return nil
	case kelos.IsConflict(err):
		// Recreated under the name since the read: read it again.
		return fmt.Errorf("task %s changed while deleting it: %w", name, err)
	}
	return refusedPermanent(err)
}

// Recover reports the deletion applied once no Task of the generation
// has the name.
func (d *RunTaskDeleter) Recover(ctx context.Context, a action.Action) (bool, error) {
	name, inbox, err := runTask(a)
	if err != nil {
		return false, err
	}
	t, _, err := d.Kelos.Get(ctx, name)
	switch {
	case kelos.IsNotFound(err):
		return true, nil
	case err != nil:
		return false, err
	}
	return t.Metadata.Annotations[dispatch.InboxAnnotation] != inbox, nil
}
