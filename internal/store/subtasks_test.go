package store_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// subtaskParent is the task whose agent creates the subtasks.
const subtaskParent = 40

// The states a test's proposal is created in: approved as the owner's
// go leaves it, proposed as every agent's subtask starts.
const (
	approved = route.ProposalApproved
	proposed = route.ProposalProposed
)

// proposals is the command family's decision recording a create-subtasks
// batch of parent: one proposal per mode, in order, each blocked by the
// one before it, the batch's wake asked when wake is set.
func proposals(key string, parent int64, wake bool, states ...string) route.Decision {
	batch := route.BatchKey(parent, key)
	w := &route.SubtaskWrites{Parent: parent, Batch: batch}
	if wake {
		w.WakeKey, w.WakeBatch = batch, true
	}
	for i, state := range states {
		p := route.NewProposal{Key: route.SubtaskKey(batch, i), Position: i, Title: fmt.Sprintf("S%d", i), Mode: "do",
			State: state}
		if i > 0 {
			p.BlockedBy = []string{route.SubtaskKey(batch, i-1)}
		}
		w.Proposals = append(w.Proposals, p)
	}
	return commandDecision(key, w)
}

// commandDecision is a task command's decision with subtask writes w.
func commandDecision(key string, w *route.SubtaskWrites) route.Decision {
	return route.Decision{Outcome: route.Act, DeliveryKey: "command/task/40/" + key, Subtasks: w,
		Families: []route.FamilyDecision{{Family: run.TaskCommand, Outcome: route.Act}}}
}

// decide is the owner's go or no-go on parent's proposals (none: all).
func decide(key string, approve bool, ids ...int64) route.Decision {
	return commandDecision(key, &route.SubtaskWrites{Parent: subtaskParent,
		Decide: &route.ProposalDecision{Approve: approve, Proposals: ids, By: "command/task/40/" + key}})
}

// complete accepts a row keyed key and completes it with dec.
func complete(t *testing.T, s *store.Store, key string, dec route.Decision) route.Decision {
	t.Helper()
	return completeAs(t, s, s, key, dec)
}

// completeAs is complete, the row accepted by receiver.
func completeAs(t *testing.T, receiver, s *store.Store, key string, dec route.Decision) route.Decision {
	t.Helper()
	acceptRequest(t, receiver, key, "command/"+key)
	got, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// link links proposal position i of key's batch to task 100+i, with its
// task row in status.
func link(t *testing.T, s *store.Store, dbURL, key string, i int, status string) int64 {
	t.Helper()
	sub := int64(100 + i)
	seedSchedTask(t, dbURL, sub, status, 0)
	if _, err := s.LinkProposal(ctx, route.SubtaskKey(route.BatchKey(subtaskParent, key), i), sub, 136); err != nil {
		t.Fatal(err)
	}
	return sub
}

// manyProposals is more proposals than a task held when Gordon capped
// them (24 per task): nothing caps them now.
const manyProposals = 100

// proposedStates are n proposed states.
func proposedStates(n int) []string {
	states := make([]string, n)
	for i := range states {
		states[i] = proposed
	}
	return states
}

// TestProposalsRecordedOnce: a batch is recorded with its blockers by
// proposal id, however many proposals the parent holds, and a batch
// recorded already is not recorded again.
func TestProposalsRecordedOnce(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", proposals("k1", subtaskParent, false, approved, proposed))
	have, err := s.AgentSubtasksOf(ctx, subtaskParent)
	if err != nil || len(have.Items) != 2 || !slices.Equal(have.Items[1].BlockedBy, []int64{have.Items[0].ID}) ||
		have.Items[0].State != route.ProposalApproved || have.Items[1].State != route.ProposalProposed {
		t.Fatalf("subtasks %+v, %v", have, err)
	}
	states := proposedStates(manyProposals)
	got := complete(t, s, "k2", proposals("k2", subtaskParent, false, states...))
	if fd := got.Families[0]; fd.Outcome != route.Act || fd.Reason != "" || got.Subtasks == nil {
		t.Errorf("many proposals %+v, want them recorded", got)
	}
	want := 2 + manyProposals
	var n int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM agent_subtasks`, nil, &n)
	if n != want {
		t.Errorf("%d proposals stored, want %d", n, want)
	}
	// The k2 batch again, under another request, with two proposals more
	// and every one approved: recorded already, so none of it is written,
	// not even the positions the first record lacks.
	again := make([]string, manyProposals+2)
	for i := range again {
		again[i] = approved
	}
	got = complete(t, s, "k2-again", proposals("k2", subtaskParent, false, again...))
	if fd := got.Families[0]; fd.Outcome != route.Act || fd.Reason != "" {
		t.Errorf("batch again %+v, want it accepted as recorded", got)
	}
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM agent_subtasks`, nil, &n)
	if n != want {
		t.Errorf("%d proposals stored after the batch again, want %d", n, want)
	}
	var approvedK2 int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM agent_subtasks WHERE batch = $1 AND state = $2`,
		[]any{route.BatchKey(subtaskParent, "k2"), approved}, &approvedK2)
	if approvedK2 != 0 {
		t.Errorf("%d proposals of the batch approved after it again, want none", approvedK2)
	}
}

// TestHandledRequestWritesNoSubtasks: a delivery of a request another
// row already handled records none of its subtask writes.
func TestHandledRequestWritesNoSubtasks(t *testing.T) {
	s, dbURL := storetest.Open(t)
	dec := proposals("k1", subtaskParent, false, proposed)
	dec.Families[0].Actions = route.RejectedClose(99)
	acceptRequest(t, s, "c1", "vikunja/comment/7")
	acceptRequest(t, s, "c2", "vikunja/comment/7")
	for range 2 {
		if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec); err != nil {
			t.Fatal(err)
		}
		dec = proposals("k2", subtaskParent, false, proposed)
		dec.Families[0].Actions = route.RejectedClose(99)
	}
	var batches []string
	storetest.QueryRow(t, dbURL, `SELECT array_agg(DISTINCT batch) FROM agent_subtasks`, nil, &batches)
	if !slices.Equal(batches, []string{route.BatchKey(subtaskParent, "k1")}) {
		t.Errorf("batches %v, want only the handling row's", batches)
	}
}

// TestDecideOnceUnderConcurrency: two go or no-go commands on the same
// proposals at once: exactly one moves them, the other is a duplicate;
// a rejected subtask already created is closed as won't do.
func TestDecideOnceUnderConcurrency(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", proposals("k1", subtaskParent, false, proposed, proposed))
	link(t, s, dbURL, "k1", 0, route.StatusBacklog)
	acceptRequest(t, s, "a", "command/a")
	acceptRequest(t, s, "r", "command/r")
	items, err := s.Claim(ctx, "w", 2, testTTL)
	if err != nil || len(items) != 2 {
		t.Fatalf("Claim = %d, %v", len(items), err)
	}
	decs := []route.Decision{decide("a", true), decide("r", false)}
	got := make([]route.Decision, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range items {
		wg.Go(func() { got[i], errs[i] = s.Complete(ctx, items[i].Lease, decs[i]) })
	}
	wg.Wait()
	acted := 0
	for i := range got {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		switch got[i].Families[0].Outcome {
		case route.Act:
			acted++
		case route.Duplicate:
		default:
			t.Errorf("decision %+v", got[i])

		}
	}
	var states []string
	storetest.QueryRow(t, dbURL, `SELECT array_agg(DISTINCT state) FROM agent_subtasks`, nil, &states)
	if acted != 1 || len(states) != 1 {
		t.Fatalf("%d decisions acted, states %v; want one decision, one state", acted, states)
	}
	var closes int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM actions WHERE target = 'task/100'`, nil, &closes)
	if want := map[string]int{route.ProposalRejected: 2, route.ProposalApproved: 0}[states[0]]; closes != want {
		t.Errorf("%d close actions for %s, want %d", closes, states[0], want)
	}
}

// TestLinkAfterRejectCloses: a proposal rejected before its task was
// linked tells the link it is rejected (the action closes the task); a
// link is made once.
func TestLinkAfterRejectCloses(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", proposals("k1", subtaskParent, false, proposed))
	complete(t, s, "r", decide("r", false))
	seedSchedTask(t, dbURL, 100, route.StatusBacklog, 0)
	key := route.SubtaskKey(route.BatchKey(subtaskParent, "k1"), 0)
	p, err := s.LinkProposal(ctx, key, 100, 136)
	if err != nil || p.State != route.ProposalRejected || p.Subtask != 100 {
		t.Fatalf("link %+v, %v; want rejected, linked", p, err)
	}
	if _, err := s.LinkProposal(ctx, key, 101, 136); err == nil {
		t.Error("a second task linked to the proposal")
	}
}

// wakeCommands are the wake commands queued, by wake.
func wakeCommands(t *testing.T, dbURL string) []int64 {
	t.Helper()
	var ids []int64
	storetest.QueryRow(t, dbURL, `SELECT coalesce(array_agg((convert_from(body, 'UTF8')::jsonb->>'wake')::bigint
		ORDER BY 1), '{}') FROM inbox WHERE headers->>$1 = $2`, []any{store.SyntheticHeader, store.SyntheticWake}, &ids)
	return ids
}

// TestWakeFiresAtRecordTime: a wake asked after its last subtask settled
// fires as it is recorded: no wake is lost to the order.
func TestWakeFiresAtRecordTime(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", proposals("k1", subtaskParent, false, approved))
	link(t, s, dbURL, "k1", 0, route.StatusDone)
	complete(t, s, "w1", commandDecision("w1", &route.SubtaskWrites{Parent: subtaskParent, WakeKey: "t40.w1"}))
	if got := wakeCommands(t, dbURL); len(got) != 1 {
		t.Fatalf("wake commands %v, want one", got)
	}
	w, err := s.FiredWakeOf(ctx, subtaskParent, wakeCommands(t, dbURL)[0])
	if err != nil || len(w.Results) != 1 || w.Results[0].Outcome != route.OutcomeDone || w.Results[0].Subtask != 100 {
		t.Fatalf("fired %+v, %v", w, err)
	}
	// The parent's read names the fired wake, whose command the router
	// looks up by its delivery key (route's awaitsWake).
	fired := wakeCommands(t, dbURL)
	if have, err := s.AgentSubtasksOf(ctx, subtaskParent); err != nil || have.Wake != nil ||
		!slices.Equal(have.Fired, fired) {
		t.Fatalf("AgentSubtasksOf = %+v, %v; want fired %v, none pending", have, err, fired)
	}
	var queued bool
	storetest.QueryRow(t, dbURL, `SELECT EXISTS (SELECT 1 FROM inbox WHERE delivery_key = $1)`,
		[]any{event.WakeCommand(subtaskParent, fired[0]).DeliveryKey()}, &queued)
	if !queued {
		t.Fatalf("no inbox row keyed %q", event.WakeCommand(subtaskParent, fired[0]).DeliveryKey())
	}
	// Nothing left to wait for: a new request is refused at commit.
	got := complete(t, s, "w2", commandDecision("w2", &route.SubtaskWrites{Parent: subtaskParent, WakeKey: "t40.w2"}))
	if fd := got.Families[0]; fd.Outcome != route.Ignore || fd.Reason != route.ReasonNothingToWaitFor {
		t.Errorf("second wait %+v, want nothing to wait for", fd)
	}
}

// TestWakeFiresOnceUnderConcurrentCompletions: the wake's two subtasks
// finish at once, through the run end and the task sync's close: the
// wake fires exactly once, whichever commits last. Repeated, so both
// orders run.
func TestWakeFiresOnceUnderConcurrentCompletions(t *testing.T) {
	const rounds = 8
	for round := range rounds {
		s, dbURL := storetest.Open(t)
		complete(t, s, "k1", proposals("k1", subtaskParent, true, approved, approved))
		a := link(t, s, dbURL, "k1", 0, route.StatusRunning)
		b := link(t, s, dbURL, "k1", 1, route.StatusRunning)
		seedActiveRun(t, dbURL, "run-a", schedProject, a)
		accept(t, s, "obs")
		inbox := claimOne(t, s, "w").ID
		var wg sync.WaitGroup
		errs := make([]error, 2)
		wg.Go(func() {
			errs[0] = s.ChangeRunStatus(ctx, "", inbox, route.StatusChange{TaskID: a, Status: route.StatusWaitingOnYou,
				From: []string{route.StatusRunning}})
		})
		wg.Go(func() { _, errs[1] = s.CloseSeeded(ctx, []int64{b}, store.StatusDone) })
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		if got := wakeCommands(t, dbURL); len(got) != 1 {
			t.Fatalf("round %d: wake commands %v, want exactly one", round, got)
		}
		if n, err := s.FirePendingWakes(ctx, 10); err != nil || n != 0 {
			t.Fatalf("round %d: backstop fired %d, %v; want none left", round, n, err)
		}
	}
}

// TestWakeRecordRacesLastCompletion: the wake is asked while its last
// subtask is closed: it fires exactly once, at record time or at the
// close, never neither.
func TestWakeRecordRacesLastCompletion(t *testing.T) {
	const rounds = 8
	for round := range rounds {
		s, dbURL := storetest.Open(t)
		complete(t, s, "k1", proposals("k1", subtaskParent, false, approved))
		sub := link(t, s, dbURL, "k1", 0, route.StatusRunning)
		accept(t, s, "w1")
		lease := claimOne(t, s, "w").Lease
		var wg sync.WaitGroup
		errs := make([]error, 2)
		wg.Go(func() {
			_, errs[0] = s.Complete(ctx, lease, commandDecision("w1",
				&route.SubtaskWrites{Parent: subtaskParent, WakeKey: "t40.w1"}))
		})
		wg.Go(func() { _, errs[1] = s.CloseSeeded(ctx, []int64{sub}, store.StatusDone) })
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		if got := wakeCommands(t, dbURL); len(got) != 1 {
			t.Fatalf("round %d: wake commands %v, want exactly one", round, got)
		}
	}
}

// TestRejectedProposalsWakeTheAgent: a wake over proposals the owner
// rejects fires with their outcome, and a subtask blocked by a
// cancelled one is reported blocked.
func TestRejectedProposalsWakeTheAgent(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", proposals("k1", subtaskParent, true, approved, approved, proposed))
	a := link(t, s, dbURL, "k1", 0, route.StatusRunning)
	link(t, s, dbURL, "k1", 1, route.StatusBacklog)
	seedActiveRun(t, dbURL, "run-a", schedProject, a)
	accept(t, s, "obs")
	inbox := claimOne(t, s, "w").ID
	if err := s.ChangeRunStatus(ctx, "", inbox, route.StatusChange{TaskID: a, Status: route.StatusBacklog}); err != nil {
		t.Fatal(err)
	}
	if got := wakeCommands(t, dbURL); len(got) != 0 {
		t.Fatalf("wake fired %v with a proposal waiting", got)
	}
	complete(t, s, "r", decide("r", false))
	ids := wakeCommands(t, dbURL)
	if len(ids) != 1 {
		t.Fatalf("wake commands %v, want one", ids)
	}
	w, err := s.FiredWakeOf(ctx, subtaskParent, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	var outcomes []route.SubtaskOutcome
	for _, r := range w.Results {
		outcomes = append(outcomes, r.Outcome)
	}
	if want := []route.SubtaskOutcome{route.OutcomeCancelled, route.OutcomeBlocked, route.OutcomeRejected}; !slices.Equal(outcomes, want) {
		t.Errorf("outcomes %v, want %v", outcomes, want)
	}
}

// TestRunEndWhileWaitingForSubtasks: the run that asked for a wake ends
// with the task running while it waits for its subtasks; with a proposal
// waiting for the owner's go it waits on the owner; the go, with the
// wake still pending, sets it running again.
func TestRunEndWhileWaitingForSubtasks(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, subtaskParent, route.StatusRunning, 0)
	complete(t, s, "k1", proposals("k1", subtaskParent, true, approved))
	link(t, s, dbURL, "k1", 0, route.StatusBacklog)
	accept(t, s, "obs")
	inbox := claimOne(t, s, "w").ID
	end := route.StatusChange{TaskID: subtaskParent, Status: route.StatusWaitingOnYou,
		From: []string{route.StatusQueued, route.StatusRunning}, UnlessWaking: true}
	if err := s.ChangeRunStatus(ctx, "", inbox, end); err != nil {
		t.Fatal(err)
	}
	if st := taskStatus(t, dbURL, subtaskParent); st != route.StatusRunning {
		t.Fatalf("status %s after the run end, want running", st)
	}
	complete(t, s, "k2", proposals("k2", subtaskParent, true, proposed))
	if err := s.ChangeRunStatus(ctx, "", inbox, end); err != nil {
		t.Fatal(err)
	}
	if st := taskStatus(t, dbURL, subtaskParent); st != route.StatusWaitingOnYou {
		t.Fatalf("status %s with a proposal waiting, want waiting_on_you", st)
	}
	got := complete(t, s, "a", decide("a", true))
	if got.StatusChange == nil || taskStatus(t, dbURL, subtaskParent) != route.StatusRunning {
		t.Errorf("status after the go %s (%+v), want running", taskStatus(t, dbURL, subtaskParent), got.StatusChange)
	}
}

// TestWaitDecidedAfterTheRunEnded: a wake request decided once its run
// ended (the row waiting on the owner) sets the task running, waiting
// for its subtasks.
func TestWaitDecidedAfterTheRunEnded(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, subtaskParent, route.StatusWaitingOnYou, 0)
	complete(t, s, "k1", proposals("k1", subtaskParent, false, approved))
	link(t, s, dbURL, "k1", 0, route.StatusRunning)
	got := complete(t, s, "w1", commandDecision("w1", &route.SubtaskWrites{Parent: subtaskParent, WakeKey: "t40.w1"}))
	if got.StatusChange == nil || taskStatus(t, dbURL, subtaskParent) != route.StatusRunning {
		t.Errorf("status %s (%+v), want running", taskStatus(t, dbURL, subtaskParent), got.StatusChange)
	}
}

func taskStatus(t *testing.T, dbURL string, task int64) string {
	t.Helper()
	var st string
	storetest.QueryRow(t, dbURL, `SELECT status FROM tasks WHERE id = $1`, []any{task}, &st)
	return st
}

// TestBackstopFiresAMissedWake: a member settled by a write that tried
// no wake (here a direct update) fires on the backstop's pass, once.
func TestBackstopFiresAMissedWake(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", proposals("k1", subtaskParent, true, approved))
	sub := link(t, s, dbURL, "k1", 0, route.StatusRunning)
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'done' WHERE id = $1`, sub)
	for i, want := range []int{1, 0} {
		if n, err := s.FirePendingWakes(ctx, 10); err != nil || n != want {
			t.Fatalf("pass %d fired %d, %v; want %d", i, n, err, want)
		}
	}
	if got := wakeCommands(t, dbURL); len(got) != 1 {
		t.Errorf("wake commands %v, want one", got)
	}
}

// TestWakeCommandIsRoutable: the queued wake parses as Gordon's own wake
// command of the parent.
func TestWakeCommandIsRoutable(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", proposals("k1", subtaskParent, false, approved))
	link(t, s, dbURL, "k1", 0, route.StatusWontDo)
	complete(t, s, "w1", commandDecision("w1", &route.SubtaskWrites{Parent: subtaskParent, WakeKey: "t40.w1"}))
	var body []byte
	var headers map[string]string
	storetest.QueryRow(t, dbURL, `SELECT body, headers FROM inbox WHERE headers ? $1 AND headers->>$1 = $2`,
		[]any{store.SyntheticHeader, store.SyntheticWake}, &body, &headers)
	ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: body, Headers: headers})
	if err != nil || ev.Command.Name != event.CommandWake || ev.Command.Task != subtaskParent || ev.Command.Wake == 0 {
		t.Fatalf("wake %+v, %v", ev.Command, err)
	}
	var raw json.RawMessage
	storetest.QueryRow(t, dbURL, `SELECT results FROM subtask_wakes`, nil, &raw)
	if !json.Valid(raw) {
		t.Errorf("results %s", raw)
	}
}

// TestGoOnAnArchivedParentKeepsItsStatus: the owner's go on the
// proposals of an archived parent waiting for its subtasks approves them
// and leaves its status as it is: Gordon starts no run of it.
func TestGoOnAnArchivedParentKeepsItsStatus(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, subtaskParent, route.StatusRunning, 0)
	complete(t, s, "k1", proposals("k1", subtaskParent, true, approved))
	link(t, s, dbURL, "k1", 0, route.StatusBacklog)
	complete(t, s, "k2", proposals("k2", subtaskParent, true, proposed))
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = $2, archived_at = now() WHERE id = $1`,
		subtaskParent, route.StatusWaitingOnYou)
	got := complete(t, s, "a", decide("a", true))
	if got.StatusChange != nil || taskStatus(t, dbURL, subtaskParent) != route.StatusWaitingOnYou {
		t.Errorf("status after the go %s (%+v), want waiting_on_you unchanged", taskStatus(t, dbURL, subtaskParent),
			got.StatusChange)
	}
	var waiting int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM agent_subtasks WHERE parent = $1 AND state = 'proposed'`,
		[]any{subtaskParent}, &waiting)
	if waiting != 0 {
		t.Errorf("%d proposals still waiting, want the go to approve them", waiting)
	}
}
