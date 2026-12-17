package store_test

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// proposalStates records a batch of three subtasks of subtaskParent
// (two proposed, one approved), links them to tasks 100, 101 and 102 in the
// backlog, and rejects the second: 100 proposed, 101 rejected, 102
// approved.
func proposalStates(t *testing.T, s *store.Store, dbURL string) {
	t.Helper()
	seedSchedTask(t, dbURL, subtaskParent, route.StatusRunning, 0)
	complete(t, s, "k1", proposals("k1", subtaskParent, false, proposed, proposed, approved))
	for i := range 3 {
		link(t, s, dbURL, "k1", i, route.StatusBacklog)
	}
	have, err := s.AgentSubtasksOf(ctx, subtaskParent)
	if err != nil {
		t.Fatal(err)
	}
	complete(t, s, "no", decide("no", false, have.Items[1].ID))
}

// TestChainStartsNoUnapprovedProposal: a chain's (or the scheduler's)
// starts are checked at commit, whatever the router read: a proposed
// subtask waits for the go, a rejected one is finished, and only the
// approved one's start command is queued.
func TestChainStartsNoUnapprovedProposal(t *testing.T) {
	s, dbURL := storetest.Open(t)
	proposalStates(t, s, dbURL)
	accept(t, s, "c1")
	got, err := s.Complete(ctx, claimOne(t, s, "w").Lease, chainDecision("c1", subtaskParent, true, 100, 101, 102))
	if err != nil {
		t.Fatal(err)
	}
	if q := queuedStarts(t, dbURL); !slices.Equal(q, []int64{102}) {
		t.Fatalf("queued %v, want only the approved 102", q)
	}
	fd := got.Families[0]
	want := map[int64]route.NodeState{100: route.NodeProposed, 101: route.NodeFinished, 102: route.NodeStarting}
	if st := nodeStates(fd.Schedule); !maps.Equal(st, want) || len(fd.Starts) != 1 {
		t.Errorf("nodes %v, starts %+v, want %v", st, fd.Starts, want)
	}
	// None approved: no start at all, the chain waiting.
	accept(t, s, "c2")
	got, err = s.Complete(ctx, claimOne(t, s, "w").Lease, chainDecision("c2", subtaskParent, false, 100))
	if err != nil || len(got.Families[0].Starts) != 0 || got.Families[0].Reason != route.ReasonChainWaiting {
		t.Errorf("decision %+v (%v), want no start", got.Families[0], err)
	}
}

// startDecision is an owner's start command dispatching task's
// implementation run and making it running.
func startDecision(key string, task int64) route.Decision {
	id := run.Identity{Family: run.TaskImplement, Project: schedProject, Variant: "claude-opus", TaskID: task}
	return route.Decision{Outcome: route.Dispatch, DeliveryKey: key,
		StatusChange: &route.StatusChange{TaskID: task, Status: route.StatusRunning},
		Families: []route.FamilyDecision{{Family: run.TaskCommand, Outcome: route.Dispatch,
			Runs: []route.Run{{Name: id.Name(), Identity: id, Profile: profile.Resolved{ConfigVersion: "v1"}}}}}}
}

// TestStartRunOfUnapprovedProposalRefused: a start run of an agent's
// subtask the owner has not approved is refused at commit (no run, no
// running), whichever path decided it; an approved one's is recorded.
func TestStartRunOfUnapprovedProposalRefused(t *testing.T) {
	s, dbURL := storetest.Open(t)
	proposalStates(t, s, dbURL)
	for _, c := range []struct {
		task   int64
		refuse bool
	}{{100, true}, {101, true}, {102, false}} {
		key := fmt.Sprintf("start-%d", c.task)
		accept(t, s, key)
		got, err := s.Complete(ctx, claimOne(t, s, "w").Lease, startDecision(key, c.task))
		if err != nil {
			t.Fatal(err)
		}
		var runs int
		var status string
		storetest.QueryRow(t, dbURL, `SELECT count(*) FROM runs WHERE identity->>'task_id' = $1::bigint::text`,
			[]any{c.task}, &runs)
		storetest.QueryRow(t, dbURL, `SELECT status FROM tasks WHERE task_key = $1`, []any{c.task}, &status)
		fd := got.Families[0]
		switch {
		case c.refuse && (fd.Outcome != route.Ignore || fd.Reason != route.ReasonProposalNotApproved || runs != 0 ||
			status != route.StatusBacklog || got.StatusChange != nil):
			t.Errorf("task %d: %s/%s, %d runs, status %s, want refused", c.task, fd.Outcome, fd.Reason, runs, status)
		case !c.refuse && (fd.Outcome != route.Dispatch || runs != 1 || status != route.StatusRunning):
			t.Errorf("task %d: %s/%s, %d runs, status %s, want started", c.task, fd.Outcome, fd.Reason, runs, status)
		}
	}
}

// TestOwnProposalState: a task's agent subtasks carry its own
// proposal's state, for the router's refusal of an unapproved start.
func TestOwnProposalState(t *testing.T) {
	s, dbURL := storetest.Open(t)
	proposalStates(t, s, dbURL)
	for task, want := range map[int64]string{100: route.ProposalProposed, 101: route.ProposalRejected,
		102: route.ProposalApproved, subtaskParent: ""} {
		have, err := s.AgentSubtasksOf(ctx, task)
		if err != nil || have.Own != want || have.Nested != (want != "") ||
			have.Unapproved() != (want == route.ProposalProposed || want == route.ProposalRejected) {
			t.Errorf("task %d: %+v (%v), want own %q", task, have, err, want)
		}
	}
}
