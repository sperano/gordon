package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// TaskAgents reads and writes a task row's agent (store.Store's
// TaskAgent and SetTaskAgent): store.ErrNoTaskRow for a task without a
// row, whose agent the task sync derives from its assignees once it has
// one.
type TaskAgents interface {
	TaskAgent(ctx context.Context, vikunjaID int64) (string, error)
	SetTaskAgent(ctx context.Context, vikunjaID int64, agent string) error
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
	t, err := e.W.Task(ctx, id)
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

// setAgent runs swapAgent holding the task's lock, so two set-agent
// actions of one task never both read the same assignees and leave two
// agents assigned.
func (e *Executor) setAgent(ctx context.Context, a action.Action) error {
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	return e.Lock.WithTargetLock(ctx, string(a.Target), func(ctx context.Context) error {
		return e.swapAgent(ctx, a)
	})
}

// swapAgent unassigns the task's other agent users and assigns the
// action's agent unless it has it, then writes the row's agent: once
// Vikunja says so, so the task sync, which reads the agent from the
// assignees, never takes it back. An agent that is no user of the
// task's project fails before anything is unassigned.
func (e *Executor) swapAgent(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	t, err := e.W.Task(ctx, id)
	if err != nil {
		return err
	}
	var user int64
	if !slices.ContainsFunc(t.Assignees, func(u User) bool { return u.Username == a.Value }) {
		if user, err = e.projectUser(ctx, t, a.Value); err != nil {
			return err
		}
	}
	for _, u := range t.Assignees {
		if u.Username != a.Value && slices.Contains(e.Agents, u.Username) {
			if err := e.W.Unassign(ctx, id, u.ID); err != nil {
				return err
			}
		}
	}
	if user != 0 {
		if err := e.W.Assign(ctx, id, user); err != nil {
			return err
		}
	}
	err = e.TaskAgents.SetTaskAgent(ctx, id, a.Value)
	if err != nil && !errors.Is(err, store.ErrNoTaskRow) {
		return fmt.Errorf("set agent of task %d: %w", id, err)
	}
	return nil
}
