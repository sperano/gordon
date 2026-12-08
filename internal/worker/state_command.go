package worker

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// TaskPullRequests finds a task's agent pull request
// (store.Store.TaskPullRequest).
type TaskPullRequests interface {
	TaskPullRequest(ctx context.Context, vikunjaID int64) (repository string, number int, ok bool, err error)
}

// ProjectDefaults reads a project's settings (store.Store.ProjectSettings).
type ProjectDefaults interface {
	ProjectSettings(ctx context.Context, project string) (store.ProjectSettings, error)
}

// errNoTaskPRs and errNoDefaults are a command's read with no reader
// configured.
var (
	errNoTaskPRs  = errors.New("no task pull-request reader")
	errNoDefaults = errors.New("no project settings reader")
)

// readCommand reads what a command needs besides its task: a
// re-review's pull request, a start's project default agent. Any
// failure leaves the task unread, which the router answers with retry:
// a missing pull request or default must mean none, never a failed read.
func (s StateReader) readCommand(ctx context.Context, need route.Reads, st *route.State) error {
	var err error
	if need.TaskPullRequest {
		err = s.readTaskPullRequest(ctx, st)
	}
	if err == nil && need.ProjectDefaults {
		err = s.readDefaultAgent(ctx, st)
	}
	if err != nil {
		st.Task, st.PullRequest = nil, nil
	}
	return err
}

// readTaskPullRequest reads the task's linked pull request, fresh; none
// linked leaves State.PullRequest nil.
func (s StateReader) readTaskPullRequest(ctx context.Context, st *route.State) error {
	if s.TaskPRs == nil {
		return errNoTaskPRs
	}
	repo, number, ok, err := s.TaskPRs.TaskPullRequest(ctx, st.Task.ID)
	if err != nil || !ok {
		return err
	}
	pr, err := s.PRs.PullRequest(ctx, repo, number, false)
	if err != nil {
		return err
	}
	st.PullRequest = &pr
	return nil
}

// readDefaultAgent reads the default agent of the task's project; a
// project without settings (or not configured) has none.
func (s StateReader) readDefaultAgent(ctx context.Context, st *route.State) error {
	proj, ok := s.Config.Project(st.Task.ProjectID)
	if !ok {
		return nil
	}
	if s.Defaults == nil {
		return errNoDefaults
	}
	p, err := s.Defaults.ProjectSettings(ctx, proj.Name)
	if errors.Is(err, store.ErrNoProjectSettings) {
		return nil
	}
	if err != nil {
		return err
	}
	st.DefaultAgent = p.DefaultAgent
	return nil
}

// readNewTaskDefaults reads the settings of the project a create-task
// names; a project without settings has empty defaults. A failed read
// leaves them unread, which the router answers with retry.
func (s StateReader) readNewTaskDefaults(ctx context.Context, project string, st *route.State) error {
	if s.Defaults == nil {
		return errNoDefaults
	}
	p, err := s.Defaults.ProjectSettings(ctx, project)
	switch {
	case errors.Is(err, store.ErrNoProjectSettings):
		st.Defaults = &route.ProjectDefaults{}
		return nil
	case err != nil:
		return err
	}
	st.Defaults = &route.ProjectDefaults{Agent: p.DefaultAgent, Mode: string(p.DefaultMode), Effort: p.DefaultEffort}
	return nil
}
