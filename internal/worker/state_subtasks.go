package worker

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// AgentSubtaskReader reads a task's agent-created subtasks and its fired
// wakes (store.Store).
type AgentSubtaskReader interface {
	AgentSubtasksOf(ctx context.Context, task int64) (route.AgentSubtasks, error)
	FiredWakeOf(ctx context.Context, task, wake int64) (route.FiredWake, error)
}

// readAgentSubtasks reads the fresh task's agent subtasks, its fired
// wake for a wake command, and its project's settings for a
// create-subtasks; a failure leaves them unread, which the router
// answers with retry. Without a reader (as the steps') nothing is read:
// a command needing them waits, and no agent subtask is scheduled.
//
// It runs after the task's and its chain's Vikunja reads: the create-task
// action of an agent's subtask links the proposal (Store.LinkProposal,
// committed) before it relates the new task to its parent in Vikunja, so
// a child any earlier read saw as the parent's subtask is linked by the
// time this read runs, and the chain finds it a proposal (never a task
// to start). Read first, a link committing between the two reads would
// leave a child the chain sees with no proposal.
func (s StateReader) readAgentSubtasks(ctx context.Context, ev event.Event, need route.Reads, st *route.State) error {
	if s.Subtasks == nil {
		return nil
	}
	var errs []error
	if need.AgentSubtasks {
		a, err := s.Subtasks.AgentSubtasksOf(ctx, st.Task.ID)
		if err == nil {
			st.AgentSubtasks = &a
		}
		errs = append(errs, err)
	}
	if need.Wake && ev.Command != nil {
		w, err := s.Subtasks.FiredWakeOf(ctx, st.Task.ID, ev.Command.Wake)
		if err == nil {
			st.Wake = &w
		}
		errs = append(errs, err)
	}
	if proj, ok := s.Config.Project(st.Task.ProjectID); need.SubtaskDefaults && ok {
		errs = append(errs, s.readNewTaskDefaults(ctx, proj.Name, st))
	}
	return errors.Join(errs...)
}

// configured reports a task of a configured project: only its decisions
// read agent subtasks.
func (s StateReader) configured(t *event.Task) bool {
	_, ok := s.Config.Project(t.ProjectID)
	return ok
}
