package graphtest

import (
	"context"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// AgentSubtasksOf implements graph.Store.
func (s *Store) AgentSubtasksOf(_ context.Context, task int64) (route.AgentSubtasks, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("AgentSubtasksOf"); err != nil {
		return route.AgentSubtasks{}, err
	}
	return s.Subtasks[task], nil
}

// ProposalOf implements graph.Store.
func (s *Store) ProposalOf(_ context.Context, task int64) (store.OwnProposal, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("ProposalOf"); err != nil {
		return store.OwnProposal{}, err
	}
	for parent, have := range s.Subtasks {
		if p, ok := have.BySubtask(task); ok {
			return store.OwnProposal{ID: p.ID, Parent: parent, State: p.State}, nil
		}
		for _, p := range have.Tasks {
			if p.Subtask == task && task != 0 {
				return store.OwnProposal{ID: p.ID, Parent: parent, State: p.State, Standalone: true}, nil
			}
		}
	}
	return store.OwnProposal{}, nil
}

// PlanOf implements graph.Store.
func (s *Store) PlanOf(_ context.Context, task int64) (store.TaskPlan, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("PlanOf"); err != nil {
		return store.TaskPlan{}, err
	}
	return s.Plans[task], nil
}
