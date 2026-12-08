package store_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// chainedCreates is proposals' batch key of discuss subtasks (approved
// at once) with its wake, carrying their create-task actions, each after
// the one before it as the router chains them; each subtask is blocked
// by the one before it when blocked is set, by none otherwise.
func chainedCreates(key string, n int, blocked bool) route.Decision {
	modes := make([]string, n)
	for i := range modes {
		modes[i] = "discuss"
	}
	dec := proposals(key, subtaskParent, true, modes...)
	if !blocked {
		for i := range dec.Subtasks.Proposals {
			dec.Subtasks.Proposals[i].BlockedBy = nil
		}
	}
	batch := route.BatchKey(subtaskParent, key)
	var prev action.Action
	for i := range n {
		a := action.New(action.CreateTask, action.VikunjaProject(136), route.SubtaskKey(batch, i))
		if i > 0 {
			a = a.WaitFor(prev)
		}
		dec.Families[0].Actions = append(dec.Families[0].Actions, a)
		prev = a
	}
	return dec
}

// claimCreate claims the one due action, of kind create-task.
func claimCreate(t *testing.T, s *store.Store) store.ClaimedAction {
	t.Helper()
	cs, err := s.ClaimActions(ctx, "w", 1, testTTL)
	if err != nil || len(cs) != 1 || cs[0].Action.Kind != action.CreateTask {
		t.Fatalf("claimed %+v, %v; want one create-task", cs, err)
	}
	return cs[0]
}

// deadLetterSecond creates the batch's first subtask (done) and
// dead-letters the second's create-task.
func deadLetterSecond(t *testing.T, s *store.Store, dbURL string, dec route.Decision) {
	t.Helper()
	complete(t, s, "k1", dec)
	first := claimCreate(t, s)
	link(t, s, dbURL, "k1", 0, route.StatusDone)
	if err := s.ActionDone(ctx, first.Lease); err != nil {
		t.Fatal(err)
	}
	if err := s.ActionFailed(ctx, claimCreate(t, s).Lease, "vikunja answered 500"); err != nil {
		t.Fatal(err)
	}
}

// firedResults are the outcome/reason of each result of the parent's
// one fired wake.
func firedResults(t *testing.T, s *store.Store, dbURL string) []string {
	t.Helper()
	ids := wakeCommands(t, dbURL)
	if len(ids) != 1 {
		t.Fatalf("wake commands %v, want the wake fired once", ids)
	}
	w, err := s.FiredWakeOf(ctx, subtaskParent, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range w.Results {
		got = append(got, string(r.Outcome)+"/"+r.Reason)
	}
	return got
}

// TestDeadLetteredCreateSettlesItsSubtask: an agent's subtask whose
// create-task action is dead-lettered is failed with the action's
// error; a later one of its batch that does not wait for it, cancelled
// behind it (the batch's actions are chained), is failed too, and the
// wake waiting for them fires: its results say each could not be
// created, and why.
func TestDeadLetteredCreateSettlesItsSubtask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	deadLetterSecond(t, s, dbURL, chainedCreates("k1", 3, false))
	if ids := wakeCommands(t, dbURL); len(ids) != 0 {
		t.Fatalf("wake fired with a member still to create: %v", ids)
	}
	if n, err := s.CancelOrphans(ctx); err != nil || n != 1 {
		t.Fatalf("CancelOrphans = %d, %v, want the third create", n, err)
	}
	want := []string{"done/", "not_created/vikunja answered 500",
		"not_created/an earlier subtask of its batch could not be created"}
	if got := firedResults(t, s, dbURL); !slices.Equal(got, want) {
		t.Errorf("results %v, want %v", got, want)
	}
	have, err := s.AgentSubtasksOf(ctx, subtaskParent)
	if err != nil || have.Items[1].State != route.ProposalFailed || have.Items[1].Failure != "vikunja answered 500" {
		t.Errorf("subtasks %+v (%v), want the second failed", have.Items, err)
	}
}

// TestDeadLetteredCreateBlocksItsDependents: a sibling waiting for the
// subtask that could not be created settles blocked at once, as behind
// any blocker settled otherwise than done: the wake fires with the
// dead-letter, before its orphan's cancellation.
func TestDeadLetteredCreateBlocksItsDependents(t *testing.T) {
	s, dbURL := storetest.Open(t)
	deadLetterSecond(t, s, dbURL, chainedCreates("k1", 3, true))
	want := []string{"done/", "not_created/vikunja answered 500", "blocked/"}
	if got := firedResults(t, s, dbURL); !slices.Equal(got, want) {
		t.Errorf("results %v, want %v", got, want)
	}
	if n, err := s.CancelOrphans(ctx); err != nil || n != 1 {
		t.Fatalf("CancelOrphans = %d, %v, want the third create", n, err)
	}
}

// TestDeadLetterLeavesALinkedSubtask: a create-task dead-lettered after
// it linked its task (a later setup step failed) leaves the subtask as
// it is: created, it settles by its task.
func TestDeadLetterLeavesALinkedSubtask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", chainedCreates("k1", 1, false))
	c := claimCreate(t, s)
	link(t, s, dbURL, "k1", 0, route.StatusBacklog)
	if err := s.ActionFailed(ctx, c.Lease, "label refused"); err != nil {
		t.Fatal(err)
	}
	have, err := s.AgentSubtasksOf(ctx, subtaskParent)
	if err != nil || have.Items[0].State != route.ProposalApproved || have.Items[0].Failure != "" {
		t.Errorf("subtask %+v (%v), want it approved and linked", have.Items, err)
	}
}

// TestOwnerRejectsAnApprovedSubtaskNotCreated: the owner's no-go naming
// an approved subtask whose task is not created yet rejects it (its
// create-task then creates nothing); once linked it is not rejected.
func TestOwnerRejectsAnApprovedSubtaskNotCreated(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", proposals("k1", subtaskParent, false, "discuss", "discuss"))
	have, err := s.AgentSubtasksOf(ctx, subtaskParent)
	if err != nil {
		t.Fatal(err)
	}
	link(t, s, dbURL, "k1", 1, route.StatusBacklog)
	got := complete(t, s, "no", decide("no", false, have.Items[0].ID))
	if got.Families[0].Outcome != route.Act {
		t.Fatalf("no-go %s/%s, want it decided", got.Families[0].Outcome, got.Families[0].Reason)
	}
	got = complete(t, s, "no-linked", decide("no-linked", false, have.Items[1].ID))
	if got.Families[0].Outcome != route.Duplicate || got.Families[0].Reason != route.ReasonProposalsDecided {
		t.Errorf("no-go on a linked one %s/%s, want the duplicate", got.Families[0].Outcome, got.Families[0].Reason)
	}
	got = complete(t, s, "go", decide("go", true, have.Items[0].ID))
	if got.Families[0].Outcome != route.Duplicate {
		t.Errorf("go on a rejected one %s, want the duplicate", got.Families[0].Outcome)
	}
	p, err := s.Proposal(ctx, have.Items[0].Key)
	if err != nil || p.State != route.ProposalRejected {
		t.Errorf("proposal %+v (%v), want rejected", p, err)
	}
}

// batchCommandStatus is the status of the command row holding the
// batch's create-task actions.
func batchCommandStatus(t *testing.T, s *store.Store, dbURL string) store.CommandStatus {
	t.Helper()
	var key string
	storetest.QueryRow(t, dbURL, `SELECT DISTINCT i.delivery_key FROM inbox i JOIN actions a ON a.inbox_id = i.id
		WHERE a.kind = $1`, []any{string(action.CreateTask)}, &key)
	st, ok, err := s.CommandStatus(ctx, key)
	if err != nil || !ok {
		t.Fatalf("CommandStatus(%s) = %+v, %v, %v", key, st, ok, err)
	}
	return st
}

// TestDeadLetteredCreateNotesItsCommandAndFailsItsSubtask: one
// dead-letter of an agent subtask's create-task both fails the proposal
// and notes the batch's command row failed with the reason (after the
// first create noted it created); the orphan cancelled behind it keeps
// that first reason on the shared row. A stale lease writes neither.
func TestDeadLetteredCreateNotesItsCommandAndFailsItsSubtask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", chainedCreates("k1", 3, false))
	first := claimCreate(t, s)
	link(t, s, dbURL, "k1", 0, route.StatusDone)
	if err := s.ActionDone(ctx, first.Lease); err != nil {
		t.Fatal(err)
	}
	if st := batchCommandStatus(t, s, dbURL); st.Note != store.NoteCreated {
		t.Fatalf("after the first create: %+v, want noted created", st)
	}
	second := claimCreate(t, s)
	stale := second.Lease
	stale.Token = first.Lease.Token
	if err := s.ActionFailed(ctx, stale, "stale"); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("stale ActionFailed = %v, want ErrLeaseLost", err)
	}
	if st := batchCommandStatus(t, s, dbURL); st.Note != store.NoteCreated {
		t.Fatalf("after a stale lease: %+v, want unchanged", st)
	}
	if err := s.ActionFailed(ctx, second.Lease, "vikunja answered 500"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CancelOrphans(ctx); err != nil {
		t.Fatal(err)
	}
	want := store.NoteFailed + " vikunja answered 500"
	if st := batchCommandStatus(t, s, dbURL); st.Note != want {
		t.Errorf("command row %+v, want noted %q", st, want)
	}
	have, err := s.AgentSubtasksOf(ctx, subtaskParent)
	if err != nil {
		t.Fatal(err)
	}
	var states []string
	for _, a := range have.Items {
		states = append(states, a.State)
	}
	if !slices.Equal(states, []string{route.ProposalApproved, route.ProposalFailed, route.ProposalFailed}) {
		t.Errorf("proposal states %v, want approved, failed, failed", states)
	}
}
