package worker

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// LinkedTasks reads what a run on a pull request takes from its linked
// task's row and its project's settings (store.Store.LinkedTask).
type LinkedTasks interface {
	LinkedTask(ctx context.Context, vikunjaID int64, project string) (store.LinkedTask, error)
}

// errNoLinkedTasks is a linked task read with no reader configured.
var errNoLinkedTasks = errors.New("no linked task reader")

// readPRTask reads the fresh pull request's linked task for project: the
// task row's agent and fix-suggestions flag and the project's default
// agent, then the task's
// fresh Vikunja labels. A task Vikunja no longer has selects no cores; any
// other failure leaves the linked task unread, which the router answers
// with retry.
func (s StateReader) readPRTask(ctx context.Context, project string, st *route.State) error {
	if s.Linked == nil {
		return errNoLinkedTasks
	}
	id, _ := route.LinkedTaskID(*st.PullRequest)
	lt, err := s.Linked.LinkedTask(ctx, id, project)
	if err != nil {
		return err
	}
	t := route.PRTask{ID: id, Agent: lt.Agent, DefaultAgent: lt.DefaultAgent, FixSuggestions: lt.FixSuggestions}
	if id != 0 {
		task, err := s.Tasks.Task(ctx, id)
		switch {
		case upstream.ClassOf(err) == upstream.NotFound:
		case err != nil:
			return err
		default:
			t.Labels = task.Labels
		}
	}
	st.PRTask = &t
	return nil
}
