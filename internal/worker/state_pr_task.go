package worker

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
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
// agent, then the task's fresh Vikunja labels. A task Vikunja no longer
// has selects no cores; any other failure leaves the linked task unread,
// which the router answers with retry. A row of a project of another
// repository is no link (linkedTask): the pull request takes its
// project's default agent, no cores and no suggestions, as one linked to
// no task.
func (s StateReader) readPRTask(ctx context.Context, project string, st *route.State) error {
	id, _ := route.LinkedTaskID(*st.PullRequest)
	lt, foreign, err := s.linkedTask(ctx, *st.PullRequest, id, project)
	if err != nil {
		return err
	}
	t := route.PRTask{ID: id, Agent: lt.Agent, DefaultAgent: lt.DefaultAgent, FixSuggestions: lt.FixSuggestions}
	if id != 0 && !foreign {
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

// linkedTask reads the linked task id of pr for project. A row of a
// project the pull request's repository does not serve is ignored
// (foreign), logged, and read as the project's default agent alone, its
// flag off: a branch naming another repository's task never gives the
// pull request that task's agent, labels or fix-suggestions flag.
func (s StateReader) linkedTask(ctx context.Context, pr event.PullRequest, id int64,
	project string) (lt store.LinkedTask, foreign bool, err error) {
	if s.Linked == nil {
		return store.LinkedTask{}, false, errNoLinkedTasks
	}
	lt, err = s.Linked.LinkedTask(ctx, id, project)
	if err != nil || lt.Project == "" || s.servesRepository(lt.Project, pr.Repository) {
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

// servesRepository reports whether the routing project named project
// opens its pull requests in repository: the projects sharing a
// repository share its pull requests.
func (s StateReader) servesRepository(project, repository string) bool {
	return slices.ContainsFunc(s.Config.Projects, func(p profile.Project) bool {
		return p.Name == project && p.Repository == repository
	})
}
