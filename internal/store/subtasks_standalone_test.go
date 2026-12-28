package store_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// standalone is proposals' decision with every proposal a standalone
// task an ask filed (blocked by none).
func standalone(key string, states ...string) route.Decision {
	dec := proposals(key, subtaskParent, false, states...)
	for i := range dec.Subtasks.Proposals {
		dec.Subtasks.Proposals[i].Standalone, dec.Subtasks.Proposals[i].BlockedBy = true, nil
	}
	return dec
}

// TestStandaloneProposalsReadApart: a parent's standalone proposals are
// read apart from its subtasks, in creation order; the task one is
// linked to is unapproved but no agent's subtask, and its own proposal
// says it is standalone.
func TestStandaloneProposalsReadApart(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", proposals("k1", subtaskParent, false, proposed))
	complete(t, s, "k2", standalone("k2", proposed, proposed))
	have, err := s.AgentSubtasksOf(ctx, subtaskParent)
	if err != nil || len(have.Items) != 1 || len(have.Tasks) != 2 || have.Items[0].Title != "S0" ||
		have.Tasks[0].Key != route.SubtaskKey(route.BatchKey(subtaskParent, "k2"), 0) || have.Tasks[1].Position != 1 {
		t.Fatalf("subtasks %+v, %v", have, err)
	}
	seedSchedTask(t, dbURL, 200, route.StatusBacklog, 0)
	if _, err := s.LinkProposal(ctx, have.Tasks[0].Key, 200, 136); err != nil {
		t.Fatal(err)
	}
	own, err := s.AgentSubtasksOf(ctx, 200)
	if err != nil || own.Nested || own.Own != route.ProposalProposed || !own.Unapproved() {
		t.Errorf("filed task %+v, %v; want unapproved, not nested", own, err)
	}
	p, err := s.ProposalOf(ctx, 200)
	if err != nil || p != (store.OwnProposal{ID: have.Tasks[0].ID, Parent: subtaskParent, State: proposed,
		Standalone: true}) {
		t.Errorf("ProposalOf = %+v, %v", p, err)
	}
	sub := link(t, s, dbURL, "k1", 0, route.StatusBacklog)
	if got, err := s.AgentSubtasksOf(ctx, sub); err != nil || !got.Nested {
		t.Errorf("subtask read %+v, %v; want nested", got, err)
	}
	if p, err := s.ProposalOf(ctx, sub); err != nil || p.Standalone {
		t.Errorf("ProposalOf(subtask) = %+v, %v", p, err)
	}
}

// TestManyStandaloneProposalsLeaveRoomForSubtasks: a parent holding
// many standalone proposals still records its subtasks.
func TestManyStandaloneProposalsLeaveRoomForSubtasks(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", standalone("k1", proposedStates(manyProposals)...))
	got := complete(t, s, "k2", proposals("k2", subtaskParent, false, proposed))
	if fd := got.Families[0]; fd.Outcome != route.Act || fd.Reason != "" || got.Subtasks == nil {
		t.Errorf("a subtask after many standalone proposals %+v, want it recorded", got)
	}
	var standalones, subtasks int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FILTER (WHERE standalone), count(*) FILTER (WHERE NOT standalone)
		FROM agent_subtasks`, nil, &standalones, &subtasks)
	if standalones != manyProposals || subtasks != 1 {
		t.Errorf("%d standalone and %d subtask proposals stored, want %d and 1", standalones, subtasks, manyProposals)
	}
}

// TestDecideAllReachesStandaloneProposals: the owner's go on every
// proposal still waiting decides the standalone ones too.
func TestDecideAllReachesStandaloneProposals(t *testing.T) {
	s, _ := storetest.Open(t)
	complete(t, s, "k1", proposals("k1", subtaskParent, false, proposed))
	complete(t, s, "k2", standalone("k2", proposed))
	complete(t, s, "a", decide("a", true))
	have, err := s.AgentSubtasksOf(ctx, subtaskParent)
	if err != nil || have.Items[0].State != approved || have.Tasks[0].State != approved {
		t.Fatalf("after the go %+v, %v", have, err)
	}
}

// TestWakeLeavesStandaloneProposalsOut: a wait for every subtask leaves
// the standalone proposals out, so it fires once the subtasks settle,
// and a wait naming a standalone task's id is refused at commit as
// waiting for nothing.
func TestWakeLeavesStandaloneProposalsOut(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", proposals("k1", subtaskParent, false, approved))
	link(t, s, dbURL, "k1", 0, route.StatusDone)
	complete(t, s, "k2", standalone("k2", proposed))
	key := route.SubtaskKey(route.BatchKey(subtaskParent, "k2"), 0)
	seedSchedTask(t, dbURL, 200, route.StatusBacklog, 0)
	if _, err := s.LinkProposal(ctx, key, 200, 136); err != nil {
		t.Fatal(err)
	}
	named := complete(t, s, "w0", commandDecision("w0", &route.SubtaskWrites{Parent: subtaskParent, WakeKey: "t40.w0",
		WaitFor: []int64{200}}))
	if fd := named.Families[0]; fd.Outcome != route.Ignore || fd.Reason != route.ReasonNothingToWaitFor {
		t.Errorf("wait for a standalone task %+v, want nothing to wait for", fd)
	}
	complete(t, s, "w1", commandDecision("w1", &route.SubtaskWrites{Parent: subtaskParent, WakeKey: "t40.w1"}))
	ids := wakeCommands(t, dbURL)
	if len(ids) != 1 {
		t.Fatalf("wake commands %v, want one", ids)
	}
	w, err := s.FiredWakeOf(ctx, subtaskParent, ids[0])
	if err != nil || len(w.Results) != 1 || w.Results[0].Subtask != 100 {
		t.Fatalf("fired %+v, %v; want the subtask alone", w, err)
	}
}

// TestGoOnSubtasksResumesDespiteAStandaloneProposal: a parent waiting on
// the owner with a pending wake runs again once its subtask proposals
// are decided, a standalone one still waiting.
func TestGoOnSubtasksResumesDespiteAStandaloneProposal(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, subtaskParent, route.StatusWaitingOnYou, 0)
	complete(t, s, "k1", proposals("k1", subtaskParent, true, proposed))
	complete(t, s, "k2", standalone("k2", proposed))
	have, err := s.AgentSubtasksOf(ctx, subtaskParent)
	if err != nil || have.Wake == nil {
		t.Fatalf("subtasks %+v, %v; want a pending wake", have, err)
	}
	got := complete(t, s, "a", decide("a", true, have.Items[0].ID))
	if got.StatusChange == nil || taskStatus(t, dbURL, subtaskParent) != route.StatusRunning {
		t.Errorf("status %s (%+v), want running", taskStatus(t, dbURL, subtaskParent), got.StatusChange)
	}
}

// TestWaitingParentsLeaveApprovedStandaloneTasks: an approved standalone
// task in the backlog waits for the owner's start: its parent is no
// parent waiting for a slot.
func TestWaitingParentsLeaveApprovedStandaloneTasks(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, subtaskParent, route.StatusRunning, 0)
	complete(t, s, "k2", standalone("k2", approved))
	seedSchedTask(t, dbURL, 200, route.StatusBacklog, 0)
	if _, err := s.LinkProposal(ctx, route.SubtaskKey(route.BatchKey(subtaskParent, "k2"), 0), 200, 136); err != nil {
		t.Fatal(err)
	}
	if got, err := s.WaitingParents(ctx, schedProject, 10); err != nil || len(got) != 0 {
		t.Fatalf("WaitingParents = %v, %v, want none", got, err)
	}
	complete(t, s, "k1", proposals("k1", subtaskParent, false, approved))
	link(t, s, dbURL, "k1", 0, route.StatusBacklog)
	if got, err := s.WaitingParents(ctx, schedProject, 10); err != nil || !slices.Equal(got, []int64{subtaskParent}) {
		t.Fatalf("WaitingParents = %v, %v, want the parent of the approved subtask", got, err)
	}
}
