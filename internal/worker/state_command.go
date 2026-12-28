package worker

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// TaskPullRequests finds a task's agent pull request
// (store.Store.TaskPullRequest).
type TaskPullRequests interface {
	TaskPullRequest(ctx context.Context, taskID int64) (repository string, number int, ok bool, err error)
}

// ProjectDefaults reads a project's settings (store.Store.ProjectSettings)
// and its auto-merge default, the global one when it sets none
// (store.Store.AutoMergeDefault).
type ProjectDefaults interface {
	ProjectSettings(ctx context.Context, project string) (store.ProjectSettings, error)
	AutoMergeDefault(ctx context.Context, project string) (bool, error)
}

// RelationPaths reads whether Gordon's stored relations of a kind lead
// from one task to another (store.Store.RelationReaches).
type RelationPaths interface {
	RelationReaches(ctx context.Context, kind store.RelationKind, from, to int64) (bool, error)
}

// errNoTaskPRs, errNoDefaults and errNoRelations are a command's read
// with no reader configured.
var (
	errNoTaskPRs   = errors.New("no task pull-request reader")
	errNoDefaults  = errors.New("no project settings reader")
	errNoRelations = errors.New("no task relations reader")
)

// readCommand reads what a command needs besides its task: a
// re-review's or a merge's pull request, a start's project default
// agent, whether a set-relation closes a cycle, a merge's thread. Any
// failure leaves the task unread, which the router answers with retry:
// a missing pull request, default, cycle or notice must mean none,
// never a failed read.
func (s StateReader) readCommand(ctx context.Context, need route.Reads, ev event.Event, st *route.State) error {
	var err error
	if need.TaskPullRequest {
		err = s.readTaskPullRequest(ctx, st)
	}
	if err == nil && need.ProjectDefaults {
		err = s.readDefaultAgent(ctx, st)
	}
	if err == nil && need.RelationCycle {
		err = s.readRelationCycle(ctx, ev, st)
	}
	if err == nil && need.Thread {
		st.Comments, err = s.taskComments(ctx, st.Task.ID)
	}
	if err != nil {
		st.Task, st.PullRequest, st.Comments = nil, nil, nil
	}
	return err
}

// readRelationCycle reads whether the edge a set-relation adds closes a
// cycle: Gordon's stored relations of its kind already lead from its
// end back to its start.
func (s StateReader) readRelationCycle(ctx context.Context, ev event.Event, st *route.State) error {
	edge, ok := route.RelationEdge(*ev.Command)
	if !ok {
		return nil
	}
	if s.Relations == nil {
		return errNoRelations
	}
	cycle, err := s.Relations.RelationReaches(ctx, store.RelationKind(edge.Kind), edge.To, edge.From)
	if err != nil {
		return err
	}
	st.RelationCycle = &cycle
	return nil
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
// names, and its auto-merge default; a project without settings has
// empty defaults but the global auto-merge setting, and the accounts the
// global settings do not offer. A failed read leaves
// them unread, which the router answers with retry.
func (s StateReader) readNewTaskDefaults(ctx context.Context, project string, st *route.State) error {
	d, err := s.projectDefaults(ctx, project)
	if err == nil {
		d.OffAccounts, err = s.offAccounts(ctx)
	}
	if err == nil {
		st.Defaults = &d
	}
	return err
}

// projectDefaults reads the settings of project a create-task falls
// back on.
func (s StateReader) projectDefaults(ctx context.Context, project string) (route.ProjectDefaults, error) {
	if s.Defaults == nil {
		return route.ProjectDefaults{}, errNoDefaults
	}
	autoMerge, err := s.Defaults.AutoMergeDefault(ctx, project)
	if err != nil {
		return route.ProjectDefaults{}, err
	}
	d := route.ProjectDefaults{AutoMerge: autoMerge}
	p, err := s.Defaults.ProjectSettings(ctx, project)
	switch {
	case errors.Is(err, store.ErrNoProjectSettings):
	case err != nil:
		return route.ProjectDefaults{}, err
	default:
		d.Agent, d.Mode, d.Effort = p.DefaultAgent, string(p.DefaultMode), p.DefaultEffort
	}
	return d, nil
}
