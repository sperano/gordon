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
// It runs after the task's and its chain's reads: the create-task
// action of an agent's subtask links the proposal (Store.LinkProposal,
// committed) before it relates the new task to its parent, so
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
		errs = append(errs, s.readItemDefaults(ctx, ev, proj.Name, st))
	}
	return errors.Join(errs...)
}

// readItemDefaults reads the settings of each configured project other
// than own a standalone create-subtasks' items name (route.State.ItemDefaults);
// one not configured is the router's to refuse.
func (s StateReader) readItemDefaults(ctx context.Context, ev event.Event, own string, st *route.State) error {
	c := ev.Command
	if c == nil || c.Subtasks == nil || !c.Subtasks.Standalone {
		return nil
	}
	for _, item := range c.Subtasks.Items {
		name := item.Project
		if _, read := st.ItemDefaults[name]; read || name == "" || name == own {
			continue
		}
		if _, ok := s.Config.ProjectNamed(name); !ok {
			continue
		}
		d, err := s.projectDefaults(ctx, name)
		if err != nil {
			return err
		}
		if st.ItemDefaults == nil {
			st.ItemDefaults = map[string]route.ProjectDefaults{}
		}
		st.ItemDefaults[name] = d
	}
	return nil
}

// configured reports a task of a configured project: only its decisions
// read agent subtasks.
func (s StateReader) configured(t *event.Task) bool {
	_, ok := s.Config.Project(t.ProjectID)
	return ok
}
