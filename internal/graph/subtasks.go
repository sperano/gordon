package graph

import (
	"context"
	"fmt"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// WeighedAgentSubtasks is the proposals a task's agentSubtasks is
// weighed as reading. Nothing caps a task's proposals: this is the
// complexity weight's estimate, not a bound on what it returns.
const WeighedAgentSubtasks = 24

// AgentSubtaskRows is the rows a task's agentSubtasks is weighed as
// reading: WeighedAgentSubtasks proposals, with a task row and a run
// lookup each.
const AgentSubtaskRows = 3 * WeighedAgentSubtasks

// OwnProposalRows is the most rows a task's ownProposal reads: its
// proposal, its parent's Gordon id and the parent's task row.
const OwnProposalRows = 3

// agentSubtasks are the subtasks task's agent created, then the
// standalone tasks an ask filed from it, each with its outcome once
// settled, and its pending wake.
func (r *Resolver) agentSubtasks(ctx context.Context, task *Task) (*AgentSubtasks, error) {
	have, err := r.Store.AgentSubtasksOf(ctx, int64(task.ID))
	if err != nil {
		return nil, err
	}
	out := &AgentSubtasks{Proposals: []SubtaskProposal{}}
	for _, group := range []struct {
		items      []route.AgentSubtask
		standalone bool
	}{{have.Items, false}, {have.Tasks, true}} {
		settled := route.SettleSubtasks(group.items)
		for _, s := range group.items {
			p, err := proposal(s, settled[s.ID])
			if err != nil {
				return nil, err
			}
			p.Standalone = group.standalone
			out.Proposals = append(out.Proposals, p)
		}
	}
	if w := have.Wake; w != nil {
		out.Wake = &PendingWake{ID: ID(w.ID), Members: ids(w.Members)}
	}
	return out, nil
}

// proposal is the schema's view of an agent's subtask s, settled as o.
func proposal(s route.AgentSubtask, o route.SubtaskOutcome) (SubtaskProposal, error) {
	state, err := proposalState(s.State)
	if err != nil {
		return SubtaskProposal{}, err
	}
	p := SubtaskProposal{ID: ID(s.ID), Title: s.Title, Mode: modeEnum(s.Mode), State: state,
		BlockedBy: ids(s.BlockedBy), Outcome: optional(string(o)), Failure: optional(s.Failure),
		Cores: optional(s.Cores), Memory: optional(s.Memory), Agent: optional(s.Agent)}
	if s.TaskID != 0 {
		id := ID(s.TaskID)
		p.Task = &id
	}
	return p, nil
}

// proposalState is a stored proposal state's enum; an error for one the
// schema lacks.
func proposalState(stored string) (ProposalState, error) {
	s := ProposalState(enumName(stored))
	if !s.IsValid() {
		return "", fmt.Errorf("unknown proposal state %q", stored)
	}
	return s, nil
}

// ownProposal is task's own proposal when it is an agent's subtask or a
// standalone task an ask filed, nil otherwise.
func (r *Resolver) ownProposal(ctx context.Context, task *Task) (*OwnProposal, error) {
	stored, err := r.Store.ProposalOf(ctx, int64(task.ID))
	if err != nil || stored.ID == 0 {
		return nil, err
	}
	state, err := proposalState(stored.State)
	if err != nil {
		return nil, err
	}
	parent, err := r.taskSummary(ctx, stored.Parent)
	if err != nil {
		return nil, err
	}
	return &OwnProposal{ID: ID(stored.ID), State: state, Parent: parent, Standalone: stored.Standalone}, nil
}

// ownProposalState is the state of task's own proposal when it is an
// agent's subtask, nil otherwise.
func (r *Resolver) ownProposalState(ctx context.Context, task *Task) (*ProposalState, error) {
	stored, err := r.Store.ProposalOf(ctx, int64(task.ID))
	if err != nil || stored.ID == 0 {
		return nil, err
	}
	s, err := proposalState(stored.State)
	return &s, err
}

// decideSubtasks stores the owner's go (approve) or no-go on the task's
// proposals named, a go that also starts the task's chain with start; a
// command naming none is refused (event.Command validation).
func (r *Resolver) decideSubtasks(ctx context.Context, id ID, key string, approve, start bool,
	proposals []ID) (*CommandReceipt, error) {
	c := event.Command{Name: event.CommandRejectSubtasks, Start: start}
	if approve {
		c.Name = event.CommandApproveSubtasks
	}
	for _, p := range proposals {
		c.Proposals = append(c.Proposals, int64(p))
	}
	return r.command(ctx, id, key, c)
}

// proposedTasks are the Gordon ids of the subtasks of parent (its Gordon
// id) whose proposal waits for the owner's go.
func (r *Resolver) proposedTasks(ctx context.Context, parent int64) (map[int64]bool, error) {
	have, err := r.Store.AgentSubtasksOf(ctx, parent)
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for _, s := range have.Waiting() {
		if s.TaskID != 0 {
			out[s.TaskID] = true
		}
	}
	return out, nil
}

func ids(in []int64) []ID {
	out := make([]ID, len(in))
	for i, v := range in {
		out[i] = ID(v)
	}
	return out
}
