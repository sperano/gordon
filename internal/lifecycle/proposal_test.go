package lifecycle

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// proposalLinkCall is one LinkProposal call: the proposal's key, the
// subtask it was asked to link and the project its parent's requeue
// names.
type proposalLinkCall struct {
	key     string
	subtask int64
	project int64
}

// fakeProposals holds one proposal per key; LinkProposal records each
// call, then links it, or fails with linkErr when set. linked are the
// subtasks ProposalSubtasks answers, by Gordon id.
type fakeProposals struct {
	links   map[string]store.ProposalLink
	linked  map[string]int64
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

func (p *fakeProposals) ProposalSubtasks(_ context.Context, keys []string) (map[string]int64, error) {
	out := map[string]int64{}
	for _, k := range keys {
		if id, ok := p.linked[k]; ok {
			out[k] = id
		}
	}
	return out, nil
}

func (p *fakeProposals) LinkProposal(_ context.Context, key string, subtask, project int64) (store.ProposalLink, error) {
	p.calls = append(p.calls, proposalLinkCall{key: key, subtask: subtask, project: project})
	if p.linkErr != nil {
		return store.ProposalLink{}, p.linkErr
	}
	l := p.links[key]
	l.Subtask = subtask
	p.links[key] = l
	return l, nil
}

// proposalWorld is typedWorld creating an agent's subtask, proposal key
// newTaskCmdKey of parent 40 in state, sent at once.
func proposalWorld(t *testing.T, state string) (*Executor, *fakeGordon, *fakeStarts, *fakeProposals, route.NewTaskSpec) {
	t.Helper()
	_, ex, g, starts := typedWorld(t)
	proposals := &fakeProposals{links: map[string]store.ProposalLink{newTaskCmdKey: {Parent: 40, State: state}}}
	ex.Proposals = proposals
	spec := typedSpec()
	spec.Proposal, spec.Then = true, route.ThenStart
	return ex, g, starts, proposals, spec
}

// TestCreateTaskLinksAnAgentSubtask: an approved agent's subtask is
// created, linked to its proposal, related to the siblings it waits for
// and started; the action is applied once linked.
func TestCreateTaskLinksAnAgentSubtask(t *testing.T) {
	ex, g, starts, proposals, spec := proposalWorld(t, route.ProposalApproved)
	sibling := g.add(gordonTask{row: store.TaskRow{Project: "hollingsworth", Title: "Sibling"}})
	proposals.linked = map[string]int64{"web-k0": sibling}
	spec.SiblingBlockers = []string{"web-k0", "web-rejected"}
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	id := proposals.links[newTaskCmdKey].Subtask
	if has, _ := g.HasTaskRelation(ctx, id, store.RelationActionBlocked, sibling); !has || len(starts.queued) != 1 {
		t.Fatalf("blocked by the sibling %v, queued %v; want both", has, starts.keys())
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v; want applied", applied, err)
	}
	proposals.links[newTaskCmdKey] = store.ProposalLink{Parent: 40, State: route.ProposalApproved, Subtask: 1}
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover linked elsewhere = %v, %v; want not applied", applied, err)
	}
}

// TestCreateTaskLinksAStandaloneProposalForItsParentsProject: the link
// of a standalone task an ask filed in another project requeues its
// parent in the parent's project (the spec's), a subtask's in its own,
// whether the task is open or done.
func TestCreateTaskLinksAStandaloneProposalForItsParentsProject(t *testing.T) {
	for _, status := range []store.TaskStatus{store.StatusBacklog, store.StatusDone} {
		for parentProject, want := range map[int64]int64{0: 3, 136: 136} {
			ex, g, _, proposals, spec := proposalWorld(t, route.ProposalApproved)
			spec.ParentProject = parentProject
			id := g.add(gordonTask{createKey: NewTaskCreateKey(3, newTaskCmdKey), row: store.TaskRow{Status: status}})
			if err := ex.Execute(ctx, specAction(t, spec)); err != nil {
				t.Fatal(err)
			}
			calls := []proposalLinkCall{{key: newTaskCmdKey, subtask: id, project: want}}
			if !slices.Equal(proposals.calls, calls) {
				t.Errorf("%s, parent project %d: calls %v, want %v", status, parentProject, proposals.calls, calls)
			}
		}
	}
}

// TestCreateTaskClosesARejectedAgentSubtask: a proposal rejected once its
// task was created and linked is closed as won't do, neither related nor
// started.
func TestCreateTaskClosesARejectedAgentSubtask(t *testing.T) {
	ex, g, starts, proposals, spec := proposalWorld(t, route.ProposalApproved)
	a := specAction(t, spec)
	g.add(gordonTask{createKey: NewTaskCreateKey(3, newTaskCmdKey), row: store.TaskRow{Project: "hollingsworth"}})
	proposals.links[newTaskCmdKey] = store.ProposalLink{Parent: 40, State: route.ProposalRejected, Subtask: firstGordonID}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	got := g.get(firstGordonID)
	if got.row.Status != store.StatusWontDo || !reflect.DeepEqual(got.labels,
		[]store.TaskLabel{{Title: route.WontDoLabel, CreatedBy: gordon}}) || len(starts.queued) != 0 {
		t.Fatalf("task %+v, queued %v; want won't do, labelled, not started", got, starts.keys())
	}
	if gt, _, _ := g.GordonTaskByID(ctx, firstGordonID); len(gt.Relations) != 0 {
		t.Fatalf("relations %+v, want none", gt.Relations)
	}
}

// TestCreateTaskSkipsAnUncreatedRejectedProposal: a proposal rejected or
// failed before its task exists creates nothing and is applied; an
// unknown proposal fails for good.
func TestCreateTaskSkipsAnUncreatedRejectedProposal(t *testing.T) {
	for _, state := range []string{route.ProposalRejected, route.ProposalFailed} {
		ex, g, _, _, spec := proposalWorld(t, state)
		a := specAction(t, spec)
		if applied, err := ex.Recover(ctx, a); err != nil || !applied {
			t.Fatalf("%s: Recover = %v, %v; want applied", state, applied, err)
		}
		if err := ex.Execute(ctx, a); err != nil || len(g.ids()) != 0 {
			t.Fatalf("%s: Execute = %v, %d tasks; want none", state, err, len(g.ids()))
		}
	}
	ex, _, _, proposals, spec := proposalWorld(t, route.ProposalApproved)
	delete(proposals.links, newTaskCmdKey)
	if err := ex.Execute(ctx, specAction(t, spec)); !outcome.IsPermanent(err) || !errors.Is(err, store.ErrNoProposal) {
		t.Fatalf("unknown proposal: %v", err)
	}
}

// TestCreateTaskLinksADoneAgentSubtask: an agent's subtask closed
// between a failed attempt and its retry is still linked to its
// proposal, neither labelled nor started.
func TestCreateTaskLinksADoneAgentSubtask(t *testing.T) {
	ex, g, starts, proposals, spec := proposalWorld(t, route.ProposalApproved)
	id := g.add(gordonTask{createKey: NewTaskCreateKey(3, newTaskCmdKey), row: store.TaskRow{Project: "hollingsworth",
		Status: store.StatusDone}})
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); err != nil || len(starts.queued) != 0 || len(g.get(id).labels) != 0 {
		t.Fatalf("Execute = %v, queued %v, labels %v; want only the link", err, starts.keys(), g.get(id).labels)
	}
	if got := proposals.links[newTaskCmdKey].Subtask; got != id {
		t.Fatalf("proposal linked to %d, want %d", got, id)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v; want applied", applied, err)
	}
}

// TestCreateTaskAgentSubtaskLinkFails: a failed link is returned,
// naming the subtask's key and wrapping the cause, with nothing started,
// for an open subtask as for a done one.
func TestCreateTaskAgentSubtaskLinkFails(t *testing.T) {
	for _, status := range []store.TaskStatus{store.StatusBacklog, store.StatusDone} {
		ex, g, starts, proposals, spec := proposalWorld(t, route.ProposalApproved)
		down := errors.New("store down")
		proposals.linkErr = down
		id := g.add(gordonTask{createKey: NewTaskCreateKey(3, newTaskCmdKey), row: store.TaskRow{Status: status}})
		err := ex.Execute(ctx, specAction(t, spec))
		if !errors.Is(err, down) || err.Error() != "linking agent subtask "+newTaskCmdKey+": store down" {
			t.Fatalf("%s: Execute = %v, want the wrapped link failure", status, err)
		}
		want := []proposalLinkCall{{key: newTaskCmdKey, subtask: id, project: 3}}
		if len(starts.queued) != 0 || !slices.Equal(proposals.calls, want) {
			t.Fatalf("%s: queued %v, calls %v; want none, %v", status, starts.keys(), proposals.calls, want)
		}
	}
}
