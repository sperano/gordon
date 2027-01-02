package store_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const submitKey = "submit-task:kelos/kelos-agents/" + runName

// claimed is dispatch() whose run's claim waits for its submission:
// a label after the submit, a notice after the label.
func claimed() route.Decision {
	dec := dispatch()
	fd := &dec.Families[0]
	label := action.New(action.AddLabel, action.Task(5), "in progress").WaitFor(fd.Actions[0])
	fd.Actions = append(fd.Actions, label, action.Notice(action.Task(5), "start", runName).WaitFor(label))
	return dec
}

func claimedKinds(t *testing.T, s *store.Store) []string {
	t.Helper()
	cs, err := s.ClaimActions(ctx, "w", 10, testTTL)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range cs {
		out = append(out, string(c.Action.Kind))
		if err := s.ActionDone(ctx, c.Lease); err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(out)
	return out
}

// TestActionsWaitForTheirPrerequisite: a claim is not claimed before the
// submission it waits for is done, then each level in turn.
func TestActionsWaitForTheirPrerequisite(t *testing.T) {
	s, _ := storetest.Open(t)
	recorded(t, s, "k1", "vikunja/comment/1", claimed())
	if got := claimedKinds(t, s); !slices.Equal(got, []string{"react", "submit-task"}) {
		t.Fatalf("first claim %v, want only the actions waiting for nothing", got)
	}
	if got := claimedKinds(t, s); !slices.Equal(got, []string{"add-label"}) {
		t.Fatalf("second claim %v, want the label once the submission is done", got)
	}
	if got := claimedKinds(t, s); !slices.Equal(got, []string{"post-notice"}) {
		t.Fatalf("third claim %v, want the notice once the label is done", got)
	}
}

// TestDeadLetteredPrerequisiteCancelsItsDependents: a submission that
// failed for good claims nothing; its claim chain is cancelled, level by
// level, never claimed.
func TestDeadLetteredPrerequisiteCancelsItsDependents(t *testing.T) {
	s, dbURL := storetest.Open(t)
	recorded(t, s, "k1", "vikunja/comment/1", claimed())
	cs, err := s.ClaimActions(ctx, "w", 10, testTTL)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		if c.Action.Kind == action.SubmitTask {
			err = s.ActionFailed(ctx, c.Lease, "refused")
		} else {
			err = s.ActionDone(ctx, c.Lease)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.CancelOrphans(ctx)
	if err != nil || n != 2 {
		t.Fatalf("CancelOrphans = %d, %v, want the label and the notice", n, err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM actions WHERE state = 'done' AND last_error LIKE 'cancelled: %'`); got != 2 {
		t.Fatalf("%d cancelled actions, want 2", got)
	}
	if cs, _ := s.ClaimActions(ctx, "w", 10, testTTL); len(cs) != 0 {
		t.Fatalf("claimed %d actions after the cancellation", len(cs))
	}
}

// TestCancelRunsStopsAQueuedSubmission: a run cancelled before its Task
// exists is finished, its submission and its claim are cancelled, and a
// run already finished is left alone.
func TestCancelRunsStopsAQueuedSubmission(t *testing.T) {
	s, dbURL := storetest.Open(t)
	recorded(t, s, "k1", "vikunja/comment/1", claimed())
	stopped, err := s.CancelRuns(ctx, []string{runName, "never-recorded"})
	if err != nil || !slices.Equal(stopped, []string{runName}) {
		t.Fatalf("CancelRuns = %v, %v", stopped, err)
	}
	r, err := s.RunToSubmit(ctx, runName)
	if err != nil || !r.Submitted() {
		t.Fatalf("cancelled run %+v (%v) still submits", r, err)
	}
	var phase string
	storetest.QueryRow(t, dbURL, `SELECT phase FROM runs WHERE name = $1`, []any{runName}, &phase)
	if phase != store.PhaseCancelled {
		t.Errorf("phase %q, want %s", phase, store.PhaseCancelled)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM actions WHERE last_error = 'cancelled: run stopped'`); got != 2 {
		t.Fatalf("%d actions cancelled, want the submission and the label", got)
	}
	if again, err := s.CancelRuns(ctx, []string{runName}); err != nil || len(again) != 0 {
		t.Fatalf("second CancelRuns = %v, %v, want nothing to stop", again, err)
	}
}

// TestCompleteDropsTheClaimOfARunTakenConcurrently: a run another worker
// recorded meanwhile loses its submission and every action waiting for it.
func TestCompleteDropsTheClaimOfARunTakenConcurrently(t *testing.T) {
	s, dbURL := storetest.Open(t)
	recorded(t, s, "k1", "vikunja/comment/1", submitOnly())
	dec := claimed()
	dec.RequestKey = "vikunja/comment/2"
	acceptRequest(t, s, "k2", "vikunja/comment/2")
	rec, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec)
	if err != nil {
		t.Fatal(err)
	}
	if fd := rec.Families[0]; fd.Outcome != route.Act || len(fd.Actions) != 1 || fd.Actions[0].Kind != action.React {
		t.Fatalf("recorded %+v, want only the reaction", fd)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM actions WHERE after_key <> ''`); got != 0 {
		t.Fatalf("%d claim actions queued for a taken run", got)
	}
}

// TestCompleteQueuesRequeues: a decision's requeues are synthetic
// deliveries queued once.
func TestCompleteQueuesRequeues(t *testing.T) {
	s, dbURL := storetest.Open(t)
	accept(t, s, "k1")
	dec := route.Decision{Outcome: route.Ignore, DeliveryKey: "k1",
		Requeue: []route.Requeue{{TaskID: 7, ProjectID: 3, Depth: 1}, {TaskID: 8, ProjectID: 3, Depth: 1}}}
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec); err != nil {
		t.Fatal(err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE headers->>'X-Gordon-Synthetic' = 'requeue' AND state = 'pending'`); got != 2 {
		t.Fatalf("%d requeues queued, want 2", got)
	}
	it := claimOne(t, s, "w")
	ev, err := event.Parse(it.Delivery())
	if err != nil || ev.Kind != event.TaskUpdated || ev.OnTask.Synthetic == nil ||
		ev.OnTask.Synthetic.Requeue != "k1" || ev.OnTask.Synthetic.Depth != 1 || it.Scope != "task/project/3" {
		t.Fatalf("requeued delivery %+v (%v), scope %q", ev, err, it.Scope)
	}
	d, err := store.TaskUpdate(7, 3, event.Synthetic{Requeue: "k1", Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.Enqueue(ctx, []store.Delivery{d}); err != nil || n != 0 {
		t.Fatalf("the same requeue again stored %d (%v)", n, err)
	}
}

// TestCompleteRequeueNamesItsBlocker: the requeue of a task a done
// blocker blocked carries the blocker to the queued delivery.
func TestCompleteRequeueNamesItsBlocker(t *testing.T) {
	s, _ := storetest.Open(t)
	accept(t, s, "k1")
	dec := route.Decision{Outcome: route.Ignore, DeliveryKey: "k1",
		Requeue: []route.Requeue{{TaskID: 8, ProjectID: 3, Depth: 1, Blocker: 5}}}
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec); err != nil {
		t.Fatal(err)
	}
	ev, err := event.Parse(claimOne(t, s, "w").Delivery())
	if err != nil || ev.OnTask == nil || ev.OnTask.Task.ID != 8 || ev.OnTask.Synthetic == nil ||
		*ev.OnTask.Synthetic != (event.Synthetic{Requeue: "k1", Depth: 1, Blocker: 5}) {
		t.Fatalf("requeued delivery %+v (%v), want task 8's naming blocker 5", ev.OnTask, err)
	}
}

func TestLedgerTaskRuns(t *testing.T) {
	s, _ := storetest.Open(t)
	recorded(t, s, "k1", "vikunja/comment/1", submitOnly())
	led := s.Ledger(ctx)
	got := led.TaskRuns(5, []run.Family{run.TaskFollowUp})
	if led.Err != nil || len(got) != 1 || got[0].Name != runName || !got[0].Active || got[0].Family != run.TaskFollowUp ||
		got[0].Project != "gordon" {
		t.Fatalf("TaskRuns = %+v (%v)", got, led.Err)
	}
	if other := led.TaskRuns(5, run.AgentFamilies); len(other) != 0 {
		t.Fatalf("runs of other families %+v", other)
	}
	if none := led.TaskRuns(55, []run.Family{run.TaskFollowUp}); len(none) != 0 {
		t.Fatalf("task 55 has runs %+v (task id 5 is a prefix)", none)
	}
}

func TestRunInfo(t *testing.T) {
	s, _ := storetest.Open(t)
	recorded(t, s, "k1", "vikunja/comment/1", submitOnly())
	info, err := s.RunInfo(ctx, runName)
	if err != nil || info.Family != run.TaskFollowUp || info.Identity.CommentID != 1 || info.State != "submitting" {
		t.Fatalf("RunInfo = %+v, %v", info, err)
	}
}

func TestQueueRunActionsOnce(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := recorded(t, s, "k1", "vikunja/comment/1", submitOnly())
	a := []action.Action{action.Notice(action.Task(5), "failed", runName)}
	for range 2 {
		if err := s.QueueRunActions(ctx, id, run.TaskFailure, "gordon", a); err != nil {
			t.Fatal(err)
		}
	}
	if got := count(t, dbURL, `SELECT count(*) FROM actions WHERE family = 'task-failure'`); got != 1 {
		t.Fatalf("%d failure notices queued, want 1", got)
	}
}

// TestMarkReadyQueuedOncePerRun: a follow-up's end observed twice (a
// redelivery, a hook retried) queues one mark-ready; another run's end
// on the same pull request queues its own.
func TestMarkReadyQueuedOncePerRun(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := recorded(t, s, "k1", "vikunja/comment/1", submitOnly())
	for _, name := range []string{"followup-a", "followup-a", "followup-b"} {
		a := []action.Action{action.Ready("sperano/vigie", 4, name)}
		if err := s.QueueRunActions(ctx, id, run.PRFollowUp, "vigie", a); err != nil {
			t.Fatal(err)
		}
	}
	if got := count(t, dbURL, `SELECT count(*) FROM actions WHERE kind = 'mark-ready'`); got != 2 {
		t.Fatalf("%d mark-ready actions queued, want one per run", got)
	}
}

// TestTargetLockSerialises: a second holder of one target waits on the
// lock while the first holds it, and enters once the first returns.
func TestTargetLockSerialises(t *testing.T) {
	s, dbURL := storetest.Open(t)
	entered, held := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(held) })
	t.Cleanup(release) // a failure below still frees the first holder
	first := make(chan error, 1)
	go func() {
		first <- s.WithTargetLock(ctx, "task/5", func(context.Context) error {
			close(entered)
			<-held
			return nil
		})
	}()
	select {
	case <-entered:
	case err := <-first:
		t.Fatalf("first holder returned (%v) without entering", err)
	}
	secondIn := make(chan struct{})
	second := make(chan error, 1)
	go func() {
		second <- s.WithTargetLock(ctx, "task/5", func(context.Context) error {
			close(secondIn)
			return nil
		})
	}()
	waitForLockWaiter(t, dbURL)
	select {
	case <-secondIn:
		t.Fatal("the second holder entered while the first held the lock")
	default:
	}
	release()
	if err := <-first; err != nil {
		t.Fatalf("first holder: %v", err)
	}
	if err := <-second; err != nil {
		t.Fatalf("second holder: %v", err)
	}
	select {
	case <-secondIn:
	default:
		t.Fatal("the second holder returned without entering")
	}
}

func TestHandledRequests(t *testing.T) {
	s, _ := storetest.Open(t)
	recorded(t, s, "k1", "vikunja/comment/1", submitOnly())
	handled, err := s.HandledRequests(ctx, []string{"vikunja/comment/1", "vikunja/comment/9"})
	if err != nil || !handled["vikunja/comment/1"] || handled["vikunja/comment/9"] {
		t.Fatalf("HandledRequests = %v, %v", handled, err)
	}
}

// TestClaimedActionCarriesItsLastError: a deferred action is claimed
// again with the reason of its deferral.
func TestClaimedActionCarriesItsLastError(t *testing.T) {
	s, _ := storetest.Open(t)
	recorded(t, s, "k1", "vikunja/comment/1", submitOnly())
	first, err := s.ClaimActions(ctx, "w", 1, time.Minute)
	if err != nil || len(first) != 1 || first[0].LastError != "" {
		t.Fatalf("first claim %+v (%v), want no last error", first, err)
	}
	if err := s.ActionDefer(ctx, first[0].Lease, false, 0, "kelos", "variant x runs 1 of 1"); err != nil {
		t.Fatal(err)
	}
	again, err := s.ClaimActions(ctx, "w", 1, time.Minute)
	if err != nil || len(again) != 1 || again[0].LastError != "variant x runs 1 of 1" {
		t.Fatalf("second claim %+v (%v), want the deferral's reason", again, err)
	}
}
