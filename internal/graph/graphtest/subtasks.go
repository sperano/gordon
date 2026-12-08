package graphtest

import (
	"context"

	"github.com/sperano/gordon/internal/route"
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

// ProposalStateOf implements graph.Store.
func (s *Store) ProposalStateOf(_ context.Context, task int64) (string, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("ProposalStateOf"); err != nil {
		return "", err
	}
	for _, have := range s.Subtasks {
		if p, ok := have.BySubtask(task); ok {
			return p.State, nil
		}
	}
	return "", nil
}
