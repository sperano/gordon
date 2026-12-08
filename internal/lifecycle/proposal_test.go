package lifecycle

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// proposalLinkCall is one LinkProposal call: the proposal's key and the
// subtask it was asked to link.
type proposalLinkCall struct {
	key     string
	subtask int64
}

// fakeProposals holds one proposal per key; LinkProposal records each
// call, then links it, or fails with linkErr when set.
type fakeProposals struct {
	links   map[string]store.ProposalLink
	linkErr error
	calls   []proposalLinkCall
}

func (p *fakeProposals) Proposal(_ context.Context, key string) (store.ProposalLink, error) {
	l, ok := p.links[key]
	if !ok {
		return store.ProposalLink{}, store.ErrNoProposal
	}
	return l, nil
}

func (p *fakeProposals) ProposalSubtasks(context.Context, []string) (map[string]int64, error) {
	return map[string]int64{}, nil
}

func (p *fakeProposals) LinkProposal(_ context.Context, key string, subtask, _ int64) (store.ProposalLink, error) {
	p.calls = append(p.calls, proposalLinkCall{key: key, subtask: subtask})
	if p.linkErr != nil {
		return store.ProposalLink{}, p.linkErr
	}
	l := p.links[key]
	l.Subtask = subtask
	p.links[key] = l
	return l, nil
}

// TestCreateTaskLinksADoneAgentSubtask: an agent's subtask closed
// between a failed attempt and its retry is still linked to its
// proposal, without any Vikunja write, and is then applied.
func TestCreateTaskLinksADoneAgentSubtask(t *testing.T) {
	f, ex, _, starts := typedWorld(t)
	spec := typedSpec()
	spec.Proposal = true
	proposals := &fakeProposals{links: map[string]store.ProposalLink{
		newTaskCmdKey: {Parent: 40, State: route.ProposalApproved}}}
	ex.Proposals = proposals
	f.put(Task{ID: 50, ProjectID: 3, Title: spec.Title, CreatedBy: User{Username: gordon}, Done: true,
		Description: "<p>Do it.</p>\n" + newTaskMarkLine})
	a := specAction(t, spec)
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v, want not applied", applied, err)
	}
	if err := ex.createNewTask(ctx, a); err != nil || len(f.writes) != 0 || len(starts.queued) != 0 {
		t.Fatalf("createNewTask = %v, writes %v, queued %v; want no write", err, f.writes, starts.queued)
	}
	if got := proposals.links[newTaskCmdKey].Subtask; got != 50 {
		t.Fatalf("proposal linked to %d, want 50", got)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
}

// TestCreateTaskDoneAgentSubtaskLinkFails: a failed link of a closed
// agent subtask is returned, naming the subtask's key and wrapping the
// cause, and nothing is stamped, written or queued.
func TestCreateTaskDoneAgentSubtaskLinkFails(t *testing.T) {
	f, ex, rows, starts := typedWorld(t)
	spec := typedSpec()
	spec.Proposal = true
	down := errors.New("store down")
	proposals := &fakeProposals{links: map[string]store.ProposalLink{
		newTaskCmdKey: {Parent: 40, State: route.ProposalApproved}}, linkErr: down}
	ex.Proposals = proposals
	f.put(Task{ID: 50, ProjectID: 3, Title: spec.Title, CreatedBy: User{Username: gordon}, Done: true,
		Description: "<p>Do it.</p>\n" + newTaskMarkLine})
	a := specAction(t, spec)
	err := ex.createNewTask(ctx, a)
	if !errors.Is(err, down) || err.Error() != "linking agent subtask "+a.Value+": store down" {
		t.Fatalf("createNewTask = %v, want the wrapped link failure", err)
	}
	if len(rows.stamped) != 0 || len(f.writes) != 0 || len(starts.queued) != 0 {
		t.Fatalf("stamped %v, writes %v, queued %v; want none", rows.stamped, f.writes, starts.queued)
	}
	want := []proposalLinkCall{{key: newTaskCmdKey, subtask: 50}}
	if !slices.Equal(proposals.calls, want) {
		t.Fatalf("LinkProposal calls = %v, want %v", proposals.calls, want)
	}
}
