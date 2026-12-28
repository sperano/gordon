package graphtest

import (
	"cmp"
	"context"
	"slices"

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

// PlanningOf implements graph.Store: the planning activity of each of ids
// that has one, ordered by task id.
func (s *Store) PlanningOf(_ context.Context, ids []int64) ([]store.TaskPlanning, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("PlanningOf"); err != nil {
		return nil, err
	}
	var out []store.TaskPlanning
	for _, id := range ids {
		if p := s.Plans[id].Planning; p != nil {
			out = append(out, store.TaskPlanning{Task: id, PlanningRecord: *p})
		}
	}
	slices.SortFunc(out, func(a, b store.TaskPlanning) int { return cmp.Compare(a.Task, b.Task) })
	return out, nil
}

// PlanStampOf implements webapi.Store: the stamp of the task's plan in
// Plans (its latest revision's number, its approval and planning), the
// zero stamp without one.
func (s *Store) PlanStampOf(_ context.Context, task int64) (store.PlanStamp, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("PlanStampOf"); err != nil {
		return store.PlanStamp{}, err
	}
	p := s.Plans[task]
	var stamp store.PlanStamp
	if latest := p.Latest(); latest != nil {
		stamp.Latest = latest.Revision
	}
	if p.Approval != nil {
		stamp.Approved, stamp.Applied = p.Approval.Revision, p.Approval.Applied
	}
	if p.Planning != nil {
		at := p.Planning.UpdatedAt
		stamp.PlanningState, stamp.PlanningAt = p.Planning.State, &at
	}
	return stamp, nil
}
