package lifecycle

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// Proposals reads and links the agent subtasks a create-task action
// creates (store.Store).
type Proposals interface {
	Proposal(ctx context.Context, key string) (store.ProposalLink, error)
	ProposalSubtasks(ctx context.Context, keys []string) (map[string]int64, error)
	LinkProposal(ctx context.Context, key string, subtask, project int64) (store.ProposalLink, error)
}

// errNoProposals is a create-task of an agent's subtask with no
// proposal store.
var errNoProposals = errors.New("no proposal store")

// proposalSkipped reports an agent's subtask not to create: rejected by
// the owner before anything was created (one linked already goes on, to
// be closed by linkProposal), or failed (its action dead-lettered: an
// operator's replay of the action creates nothing its wake already
// reported as not created).
func (e *Executor) proposalSkipped(ctx context.Context, key string) (bool, error) {
	if e.Proposals == nil {
		return false, worker.Permanent(errNoProposals)
	}
	p, err := e.Proposals.Proposal(ctx, key)
	switch {
	case errors.Is(err, store.ErrNoProposal):
		return false, worker.Permanent(err)
	case err != nil:
		return false, err
	}
	return (p.State == route.ProposalRejected || p.State == route.ProposalFailed) && p.Subtask == 0, nil
}

// siblingRelations are the blocked-by relations of an agent's subtask
// to the earlier subtasks of its batch it waits for, those created (a
// sibling rejected before its creation is never created, and blocks
// nothing). Its actions run in batch order, so every sibling not
// rejected is linked before it.
func (e *Executor) siblingRelations(ctx context.Context, spec route.NewTaskSpec) ([]route.NewTaskRelation, error) {
	if len(spec.SiblingBlockers) == 0 {
		return nil, nil
	}
	linked, err := e.Proposals.ProposalSubtasks(ctx, spec.SiblingBlockers)
	if err != nil {
		return nil, err
	}
	var out []route.NewTaskRelation
	for _, k := range spec.SiblingBlockers {
		if id, ok := linked[k]; ok {
			out = append(out, route.NewTaskRelation{Kind: event.RelationBlockedBy.VikunjaKind(), Other: id})
		}
	}
	return out, nil
}

// linkProposal links the created task to its proposal before any
// relation names it a subtask, so whatever schedules the parent knows it
// for an agent's proposal; a proposal the owner rejected meanwhile is
// closed as won't do, and nothing more is set up (closed reports it).
func (e *Executor) linkProposal(ctx context.Context, project int64, key string, t Task) (closed bool, err error) {
	p, err := e.Proposals.LinkProposal(ctx, key, t.ID, project)
	if err != nil {
		return false, fmt.Errorf("linking agent subtask %s: %w", key, err)
	}
	if p.State != route.ProposalRejected {
		return false, nil
	}
	label, err := e.labelID(ctx, route.WontDoLabel)
	if err != nil {
		return false, err
	}
	if !hasLabel(t, route.WontDoLabel) {
		if err := e.W.AddLabel(ctx, t.ID, label); err != nil {
			return false, err
		}
	}
	return true, e.W.MarkDone(ctx, t.ID)
}
