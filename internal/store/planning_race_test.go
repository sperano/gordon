package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// holdTaskRow opens a transaction on dbURL that runs stmts (each with
// the transcript task's id), and returns it uncommitted.
func holdTaskRow(t *testing.T, dbURL string, stmts ...string) pgx.Tx {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tx.Rollback(context.Background()) }) //nolint:errcheck // a no-op once committed
	for _, q := range stmts {
		if _, err := tx.Exec(ctx, q, int64(transcriptTask)); err != nil {
			t.Fatal(err)
		}
	}
	return tx
}

// commitWith runs stmts in tx, then commits it.
func commitWith(t *testing.T, tx pgx.Tx, stmts ...string) {
	t.Helper()
	for _, q := range stmts {
		if _, err := tx.Exec(ctx, q, int64(transcriptTask)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// TestCancelWaitsForAReplyBeingRecorded: a pending request's cancel,
// which changes no status, still waits for a reply that holds the task
// row; the reply having answered the request meanwhile, the cancel
// (From pending) leaves the answer and its task waiting on the owner.
func TestCancelWaitsForAReplyBeingRecorded(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	acceptRequest(t, owner, "c1", "command/c1")
	lease := claimOne(t, owner, "w").Lease
	reply := holdTaskRow(t, dbURL, `SELECT 1 FROM tasks WHERE id = $1 FOR NO KEY UPDATE`)
	done := make(chan error, 1)
	go func() {
		_, err := owner.Complete(ctx, lease, planningDecision("c1", route.Act, &route.PlanningChange{
			Task: transcriptTask, Reason: route.PlanningReasonCancelled, From: route.PlanningPending}))
		done <- err
	}()
	awaitLockWaiter(t, dbURL, done)
	commitWith(t, reply, `UPDATE task_planning SET state = 'needs_answer' WHERE task_id = $1`,
		`UPDATE tasks SET status = 'waiting_on_you' WHERE id = $1`)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	expectPlanning(t, ws, "r1", route.PlanningNeedsAnswer, "")
	if got := rowStatus(t, dbURL); got != store.StatusWaitingOnYou {
		t.Errorf("status %q, want waiting_on_you", got)
	}
}

// TestReplyAfterASupersedeChangesNoStatus: a reply that read its request
// pending, then found it superseded when writing its answer, moves no
// status and notifies no one.
func TestReplyAfterASupersedeChangesNoStatus(t *testing.T) {
	for name, completed := range map[string]bool{"answered": true, "turn ended": false} {
		t.Run(name, func(t *testing.T) {
			owner, ws, dbURL := planningWorld(t)
			requestPlan(t, owner, "r1")
			cancel := holdTaskRow(t, dbURL, `UPDATE task_planning SET state = 'superseded', reason = 'cancelled'
				WHERE task_id = $1`)
			done := make(chan error, 1)
			go func() { done <- ws.RecordPlanReply(ctx, askReply(planReplyKey("r1")), "r1", completed) }()
			awaitLockWaiter(t, dbURL, done)
			commitWith(t, cancel)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonCancelled)
			if got := rowStatus(t, dbURL); got != store.StatusBacklog {
				t.Errorf("status %q, want backlog", got)
			}
			if got := notificationsAfter(t, dbURL, 0); len(got) != 0 {
				t.Errorf("notifications %v, want none", got)
			}
		})
	}
}

// TestProposePlanWaitsForAnApprovalSupersedingItsRequest: an approval
// holding the plan's head, then superseding the planning request, is
// not deadlocked by a plan proposed under that request, which waits for
// the head before reading its request and is then refused.
func TestProposePlanWaitsForAnApprovalSupersedingItsRequest(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	if _, err := ws.ProposePlan(ctx, transcriptTask, taskRevision("First"), planAuthor, ""); err != nil {
		t.Fatal(err)
	}
	requestPlan(t, owner, "r1")
	approval := holdTaskRow(t, dbURL, `UPDATE task_plans SET approved_revision = latest, approved_at = now(), resolved = '{}'
		WHERE task_id = $1`)
	done := make(chan error, 1)
	go func() {
		_, err := ws.ProposePlan(ctx, transcriptTask, taskRevision("Late"), planAuthor, "r1")
		done <- err
	}()
	awaitLockWaiter(t, dbURL, done)
	commitWith(t, approval, `UPDATE task_planning SET state = 'superseded', reason = 'started'
		WHERE task_id = $1`)
	if err := <-done; !errors.Is(err, store.ErrPlanningSuperseded) {
		t.Errorf("ProposePlan = %v, want ErrPlanningSuperseded", err)
	}
	expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonStarted)
}
