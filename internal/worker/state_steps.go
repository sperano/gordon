package worker

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/route"
)

// StepsReader reads a task's post-merge steps (store.Store.TaskSteps).
type StepsReader interface {
	TaskSteps(ctx context.Context, task int64) (route.Steps, error)
}

// SyncReader answers whether an ArgoCD Application synced a commit of a
// repository (argocd.Syncs).
type SyncReader interface {
	Synced(ctx context.Context, app, repository, sha string) (bool, error)
}

// errNoSyncs is an ArgoCD read with no reader configured.
var errNoSyncs = errors.New("no ArgoCD reader")

// readSteps reads the task's post-merge steps, then whether the
// Application its next step waits for synced the merge commit. A failed
// steps read leaves the task unread, which the router answers with
// retry: missing steps must mean none, never a failed read. A failed
// ArgoCD read leaves Synced unread, which the steps family answers with
// retry. Without a steps reader nothing is read: the task has none.
func (s StateReader) readSteps(ctx context.Context, st *route.State) error {
	if s.Steps == nil {
		return nil
	}
	steps, err := s.Steps.TaskSteps(ctx, st.Task.ID)
	if err != nil {
		st.Task = nil
		return err
	}
	st.Steps = &steps
	app := steps.NeedsSync()
	if app == "" {
		return nil
	}
	if s.Syncs == nil {
		return errNoSyncs
	}
	synced, err := s.Syncs.Synced(ctx, app, steps.Merge.Repository, steps.Merge.SHA)
	if err != nil {
		return err
	}
	st.Synced = &synced
	return nil
}
