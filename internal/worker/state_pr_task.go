package worker

import (
	"context"
	"errors"
	"log/slog"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// LinkedTasks reads what a run on a pull request takes from its linked
// task's row and its project's settings (store.Store.LinkedTask).
type LinkedTasks interface {
	LinkedTask(ctx context.Context, taskID int64, project string) (store.LinkedTask, error)
}

// errNoLinkedTasks is a linked task read with no reader configured.
var errNoLinkedTasks = errors.New("no linked task reader")

// readPRTask reads the fresh pull request's linked task for project: the
// task row's agent, effort, fix-suggestions flag and cores and memory choices
// and the project's default agent, then the task's fresh labels.
// A task that no longer exists selects nothing by label (its row's
// choices still apply); any other failure leaves the linked task unread,
// which the router answers with retry. A row of a project of another
// repository is no link (linkedTask): the pull request takes its
// project's default agent, no cores and no suggestions, as one linked to
// no task; its runs still lead with the task's Gordon id.
func (s StateReader) readPRTask(ctx context.Context, project string, st *route.State) error {
	t, err := s.prTask(ctx, project, *st.PullRequest)
	if err != nil {
		return err
	}
	st.PRTask = t
	return nil
}

// prTask is pr's linked task for project, as readPRTask reads it.
func (s StateReader) prTask(ctx context.Context, project string, pr event.PullRequest) (*route.PRTask, error) {
	ref, _ := route.LinkedTask(pr)
	lt, foreign, err := s.linkedTask(ctx, pr, ref.ID, project)
	if err != nil {
		return nil, err
	}
	t := route.PRTask{Ref: ref, Row: lt.Project != "" || foreign, Agent: lt.Agent, Effort: lt.Effort,
		DefaultAgent: lt.DefaultAgent, FixSuggestions: lt.FixSuggestions, Resources: lt.Resources}
	if t.Row && !foreign {
		task, err := s.Tasks.Task(ctx, ref.ID)
		switch {
		case upstream.ClassOf(err) == upstream.NotFound:
		case err != nil:
			return nil, err
		default:
			t.Labels = task.Labels
		}
	}
	return &t, nil
}

// linkedTask reads the linked task id of pr for project. A row of a
// project the pull request's repository does not serve is ignored
// (foreign), logged, and read as the project's default agent alone, its
// flag off: a branch naming another repository's task never gives the
// pull request that task's agent, labels, cores and memory choices or
// fix-suggestions flag.
func (s StateReader) linkedTask(ctx context.Context, pr event.PullRequest, id int64,
	project string) (lt store.LinkedTask, foreign bool, err error) {
	if s.Linked == nil {
		return store.LinkedTask{}, false, errNoLinkedTasks
	}
	lt, err = s.Linked.LinkedTask(ctx, id, project)
	if err != nil || lt.Project == "" || s.Config.ServesRepository(lt.Project, pr.Repository) {
		return lt, false, err
	}
	s.logger().Warn("linked task belongs to a project of another repository: ignored", "repository", pr.Repository,
		"pull_request", pr.Number, "task", id, "task_project", lt.Project, "project", project)
	return store.LinkedTask{DefaultAgent: lt.DefaultAgent}, true, nil
}

// logger is the reader's logger, a discarding one when none is set.
func (s StateReader) logger() *slog.Logger {
	if s.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return s.Log
}

// readRefTask reads the fresh task an agent branch names by its Gordon
// id (which the router matches the branch against); the zero ref names
// none, an error.
func (s StateReader) readRefTask(ctx context.Context, ref run.TaskRef) (event.Task, error) {
	if ref.ID == 0 {
		return event.Task{}, errNoBranchTask
	}
	return s.Tasks.Task(ctx, ref.ID)
}

// errNoBranchTask is a branch's task read for a branch naming none.
var errNoBranchTask = errors.New("the branch names no task")

// readTask reads the task need names: by its id, else the task its
// agent branch names.
func (s StateReader) readTask(ctx context.Context, need route.Reads) (event.Task, error) {
	if need.Task != 0 {
		return s.Tasks.Task(ctx, need.Task)
	}
	return s.readRefTask(ctx, need.Branch)
}
