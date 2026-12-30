package worker

import (
	"context"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// stopped is a work context the shutdown grace has cut.
func stopped() context.Context {
	c, cancel := context.WithCancel(ctx)
	cancel()
	return c
}

// TestShutdownHandsTheInboxItemBack: a decision the end of the shutdown
// grace cut releases its item at once, its attempt not counted, so the
// other replica decides it on its next claim instead of once the lease
// expires.
func TestShutdownHandsTheInboxItemBack(t *testing.T) {
	e, id := implementDelivery(t)
	e.tasks.tasks[implementTaskID] = eligible()
	items, err := e.store.Claim(ctx, "stopping", 1, testTTL)
	if err != nil || len(items) != 1 {
		t.Fatalf("Claim = %d items, %v", len(items), err)
	}
	e.proc.Process(stopped(), items[0])
	if st, attempts, _ := e.inboxRow(t, id); st != "pending" || attempts != 0 {
		t.Fatalf("cut item %s with %d attempts, want pending with none counted", st, attempts)
	}
	if n := e.count(t, `SELECT count(*) FROM inbox WHERE id = $1 AND lease_token IS NULL AND lease_until IS NULL
		AND next_attempt_at <= now()`, id); n != 1 {
		t.Fatal("cut item still leased or not due")
	}
	if v := testutil.ToFloat64(e.metric.InboxRetries.WithLabelValues(string(event.SourceTask), RetryShutdown)); v != 1 {
		t.Fatalf("shutdown retries = %v, want 1", v)
	}
	if n := e.tick(t); n != 1 {
		t.Fatalf("the other replica claimed %d items, want the handed-back one", n)
	}
	if st, _, _ := e.inboxRow(t, id); st != "done" {
		t.Fatalf("handed-back item %s after the other replica's claim, want done", st)
	}
}

// takenOverLease is the lease token another replica holds once the
// item's lease passed to it.
const takenOverLease = "00000000-0000-4000-8000-000000000001"

// TestShutdownHandBackRefusedLeavesTheLease: a cut decision whose lease
// another replica took over is not handed back: the row keeps that
// replica's lease and its attempt, no shutdown retry is counted, and
// the refusal is logged.
func TestShutdownHandBackRefusedLeavesTheLease(t *testing.T) {
	e, id := implementDelivery(t)
	e.tasks.tasks[implementTaskID] = eligible()
	items, err := e.store.Claim(ctx, "stopping", 1, testTTL)
	if err != nil || len(items) != 1 {
		t.Fatalf("Claim = %d items, %v", len(items), err)
	}
	storetest.Exec(t, e.dbURL, `UPDATE inbox SET lease_token = $2::uuid WHERE id = $1`, id, takenOverLease)
	e.proc.Process(stopped(), items[0])
	if st, attempts, _ := e.inboxRow(t, id); st != "pending" || attempts != 1 {
		t.Fatalf("refused hand-back left %s with %d attempts, want pending with the claim's one", st, attempts)
	}
	if n := e.count(t, `SELECT count(*) FROM inbox WHERE id = $1 AND lease_token = $2::uuid AND lease_until > now()`,
		id, takenOverLease); n != 1 {
		t.Fatal("refused hand-back released the other replica's lease")
	}
	if v := testutil.ToFloat64(e.metric.InboxRetries.WithLabelValues(string(event.SourceTask), RetryShutdown)); v != 0 {
		t.Fatalf("shutdown retries = %v, want 0", v)
	}
	if !strings.Contains(e.logs.String(), "hand-back on shutdown failed; the lease will expire") {
		t.Fatalf("logs lack the refused hand-back:\n%s", e.logs.String())
	}
}

// TestShutdownRecordsTheCutActionAmbiguous: an action whose write the
// end of the shutdown grace cut is recorded ambiguous, not left running
// under its lease: the next worker recovers it after its backoff.
func TestShutdownRecordsTheCutActionAmbiguous(t *testing.T) {
	e, o := outboxEnv(t, newProvider())
	h := &hangingExecutor{}
	o.Executors = map[action.Kind]Executor{action.SubmitTask: h}
	claimed, err := e.store.ClaimActions(ctx, "stopping", 1, testTTL)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("ClaimActions = %d actions, %v", len(claimed), err)
	}
	o.Perform(stopped(), claimed[0])
	if st, attempts, _ := e.actionRow(t); st != store.ActionAmbiguous || attempts != 1 || h.executes != 1 {
		t.Fatalf("cut action %s, %d attempts, %d executes; want ambiguous after one", st, attempts, h.executes)
	}
	if n := e.count(t, `SELECT count(*) FROM actions WHERE kind = 'submit-task' AND lease_token IS NULL`); n != 1 {
		t.Fatal("cut action still leased")
	}
	if e.results(o, ResultAmbiguous) != 1 {
		t.Fatal("ambiguous result not counted")
	}
}
