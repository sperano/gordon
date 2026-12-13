package lifecycle

import (
	"context"
	"errors"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// TaskAgents reads and writes a task row's agent (store.Store's
// TaskAgent and WithSetAgent): TaskAgent says store.ErrNoTaskRow for a
// task without a row, whose agent the task sync derives from its
// assignees once it has one. WithSetAgent runs swap under the task's
// lock unless a later set-agent supersedes the one keyed key, and then
// writes the row's agent on the lock's transaction.
type TaskAgents interface {
	TaskAgent(ctx context.Context, vikunjaID int64) (string, error)
	WithSetAgent(ctx context.Context, target, key string, vikunjaID int64, agent string,
		swap func(context.Context) error) (superseded bool, err error)
}

// errNoTaskAgents is a set-agent action on an executor without the task
// rows it writes.
var errNoTaskAgents = errors.New("set-agent needs the task rows")

// setAgentApplied: the task's only agent assignee is the action's agent,
// and its row says so (or it has none yet).
func (e *Executor) setAgentApplied(ctx context.Context, a action.Action) (bool, error) {
	id, err := taskTarget(a)
	if err != nil {
		return false, err
	}
	if e.TaskAgents == nil {
		return false, worker.Permanent(errNoTaskAgents)
	}
	t, err := e.task(ctx, id)
	if err != nil || !slices.Equal(e.agentAssignees(t), []string{a.Value}) {
		return false, err
	}
	agent, err := e.TaskAgents.TaskAgent(ctx, id)
	if errors.Is(err, store.ErrNoTaskRow) {
		return true, nil
	}
	return agent == a.Value, err
}

// agentAssignees are t's assignees that are agent users, in its order.
func (e *Executor) agentAssignees(t Task) []string {
	var out []string
	for _, u := range t.Assignees {
		if slices.Contains(e.Agents, u.Username) {
			out = append(out, u.Username)
		}
	}
	return out
}

// setAgent has the row's agent written holding the task's lock. An
// action a later set-agent of the task supersedes changes nothing, so the
// owner's last command wins whichever action takes the lock first.
func (e *Executor) setAgent(ctx context.Context, a action.Action) error {
	id, err := taskTarget(a)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	_, err = e.TaskAgents.WithSetAgent(ctx, string(a.Target), a.Key, id, a.Value, func(context.Context) error {
		return nil
	})
	return err
}
