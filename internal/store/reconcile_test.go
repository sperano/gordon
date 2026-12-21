package store_test

import (
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// deadLetterRetention is the retention the dead-letter tests pass.
const deadLetterRetention = 7 * 24 * time.Hour

// failedDepth is the failed actions' count in QueueStats with retention.
func failedDepth(t *testing.T, s *store.Store, retention time.Duration) int64 {
	t.Helper()
	stats, err := s.QueueStats(ctx, retention)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range stats {
		if q.Queue == store.QueueActions && q.State == store.ActionFailed {
			return q.Count
		}
	}
	return 0
}

// deadLetter fails one claimed action and returns its id.
func deadLetter(t *testing.T, s *store.Store) int64 {
	t.Helper()
	a := claimAction(t, s, "w")
	if err := s.ActionFailed(ctx, a.Lease, "permanent: 422"); err != nil {
		t.Fatal(err)
	}
	return a.ID
}

func TestQueueStatsCountsADeadLetterWithinItsRetention(t *testing.T) {
	s, dbURL := queued(t)
	id := deadLetter(t, s)
	storetest.Exec(t, dbURL, `UPDATE actions SET finished_at = now() - interval '6 days' WHERE id = $1`, id)
	if n := failedDepth(t, s, deadLetterRetention); n != 1 {
		t.Fatalf("failed depth = %d, want the 6-day-old dead letter counted", n)
	}
}

func TestQueueStatsDropsADeadLetterPastItsRetention(t *testing.T) {
	s, dbURL := queued(t)
	id := deadLetter(t, s)
	storetest.Exec(t, dbURL, `UPDATE actions SET finished_at = now() - interval '8 days' WHERE id = $1`, id)
	if n := failedDepth(t, s, deadLetterRetention); n != 0 {
		t.Fatalf("failed depth = %d, want the 8-day-old dead letter no longer counted", n)
	}
	if st, _, msg := actionState(t, dbURL, id); st != store.ActionFailed || msg != "permanent: 422" {
		t.Fatalf("state %s %q, want the row kept failed with its reason", st, msg)
	}
	if n := failedDepth(t, s, 0); n != 1 {
		t.Fatalf("failed depth without retention = %d, want every dead letter counted", n)
	}
}

func TestQueueStatsRetentionSparesOtherStates(t *testing.T) {
	s, dbURL := queued(t)
	storetest.Exec(t, dbURL, `UPDATE actions SET created_at = now() - interval '30 days'`)
	stats, err := s.QueueStats(ctx, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 1 || stats[0].Queue != store.QueueActions || stats[0].State != store.ActionPending || stats[0].Count != 2 {
		t.Fatalf("stats = %+v, want the two old pending actions counted", stats)
	}
}

// Ages the held-queue tests set, and the slack covering the test's own
// run between an update and the stats read.
const (
	heldFor   = time.Hour
	dueFor    = 90 * time.Second
	queuedFor = 2 * time.Hour
	statSlack = 30 * time.Second
	holdDelay = 30 * time.Second
)

// actionStats is QueueStats' actions queue by state.
func actionStats(t *testing.T, s *store.Store) map[string]store.QueueStat {
	t.Helper()
	stats, err := s.QueueStats(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]store.QueueStat{}
	for _, q := range stats {
		if q.Queue == store.QueueActions {
			out[q.State] = q
		}
	}
	return out
}

// wantStat fails unless st counts n rows, the oldest about age old.
func wantStat(t *testing.T, name string, st store.QueueStat, n int64, age time.Duration) {
	t.Helper()
	if st.Count != n || st.OldestAge < age || st.OldestAge >= age+statSlack {
		t.Fatalf("%s = %d rows, oldest %s; want %d, about %s", name, st.Count, st.OldestAge, n, age)
	}
}

// heldSubmission defers the submission under a branch limit, its hold
// begun heldFor ago, and leaves the reaction queued queuedFor ago and due
// dueFor ago; it returns the submission's id.
func heldSubmission(t *testing.T, s *store.Store, dbURL string) int64 {
	t.Helper()
	a := claimAction(t, s, "w")
	if a.Action.Kind != action.SubmitTask {
		t.Fatalf("claimed %s first, want the submission", a.Action.Kind)
	}
	if err := s.ActionDefer(ctx, a.Lease, false, holdDelay, "branch", "branch held by another run"); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE actions SET held_since = now() - make_interval(secs => $1) WHERE id = $2`,
		heldFor.Seconds(), a.ID)
	storetest.Exec(t, dbURL, `UPDATE actions SET created_at = now() - make_interval(secs => $1),
		next_attempt_at = now() - make_interval(secs => $2) WHERE id <> $3`,
		queuedFor.Seconds(), dueFor.Seconds(), a.ID)
	return a.ID
}

// TestQueueStatsReportsLimitHoldsApart: an action held back by a limit
// is held, aged from its hold's start, and a pending one is aged from
// when it became due, not from its creation.
func TestQueueStatsReportsLimitHoldsApart(t *testing.T) {
	s, dbURL := queued(t)
	heldSubmission(t, s, dbURL)
	got := actionStats(t, s)
	wantStat(t, "held", got[store.QueueHeld], 1, heldFor)
	wantStat(t, "pending", got[store.ActionPending], 1, dueFor)
	if len(got) != 2 {
		t.Fatalf("actions stats = %+v, want held and pending only", got)
	}
}

// TestQueueStatsHeldActionDueIsPending: a held action past its next
// attempt is due again, so a worker not claiming it shows as backlog.
func TestQueueStatsHeldActionDueIsPending(t *testing.T) {
	s, dbURL := queued(t)
	id := heldSubmission(t, s, dbURL)
	storetest.Exec(t, dbURL, `UPDATE actions SET next_attempt_at = now() - make_interval(secs => $1) WHERE id = $2`,
		(2 * dueFor).Seconds(), id)
	got := actionStats(t, s)
	wantStat(t, "pending", got[store.ActionPending], 2, 2*dueFor)
	if _, ok := got[store.QueueHeld]; ok {
		t.Fatalf("actions stats = %+v, want no held row", got)
	}
}

// TestQueueStatsPendingInBackoffIsAgeZero: a pending action waiting for
// its next attempt is not yet due, so its age is zero.
func TestQueueStatsPendingInBackoffIsAgeZero(t *testing.T) {
	s, dbURL := queued(t)
	storetest.Exec(t, dbURL, `UPDATE actions SET created_at = now() - make_interval(secs => $1),
		next_attempt_at = now() + interval '1 hour'`, queuedFor.Seconds())
	got := actionStats(t, s)
	if st := got[store.ActionPending]; st.Count != 2 || st.OldestAge != 0 {
		t.Fatalf("pending = %+v, want 2 rows aged 0", st)
	}
}

// heldSince reads an action's held_since, nil when unset.
func heldSince(t *testing.T, dbURL string, id int64) *time.Time {
	t.Helper()
	var at *time.Time
	storetest.QueryRow(t, dbURL, `SELECT held_since FROM actions WHERE id = $1`, []any{id}, &at)
	return at
}

// TestActionDeferKeepsTheHoldStart: a second deferral under a limit
// keeps when the hold began; a deferral under no limit (no executor)
// and a retry end it.
func TestActionDeferKeepsTheHoldStart(t *testing.T) {
	s, dbURL := queued(t)
	id := heldSubmission(t, s, dbURL)
	start := heldSince(t, dbURL, id)
	storetest.Exec(t, dbURL, `UPDATE actions SET next_attempt_at = now() - interval '1 second' WHERE id = $1`, id)
	b := reclaim(t, s, id)
	if err := s.ActionDefer(ctx, b.Lease, false, holdDelay, "branch", "branch held by a later run"); err != nil {
		t.Fatal(err)
	}
	if again := heldSince(t, dbURL, id); again == nil || !again.Equal(*start) {
		t.Fatalf("held_since after a second hold = %v, want %v", again, start)
	}
	storetest.Exec(t, dbURL, `UPDATE actions SET next_attempt_at = now() - interval '1 second' WHERE id = $1`, id)
	c := reclaim(t, s, id)
	if err := s.ActionDefer(ctx, c.Lease, false, holdDelay, "", "no executor"); err != nil {
		t.Fatal(err)
	}
	if at := heldSince(t, dbURL, id); at != nil {
		t.Fatalf("held_since after a deferral under no limit = %v, want NULL", at)
	}
	// reclaim claimed the due reaction too: it is running.
	if st := actionStats(t, s); st[store.QueueHeld].Count != 0 || st[store.ActionPending].Count != 1 {
		t.Fatalf("actions stats = %+v, want the submission pending, none held", st)
	}
	storetest.Exec(t, dbURL, `UPDATE actions SET held_since = now(), next_attempt_at = now() - interval '1 second'
		WHERE id = $1`, id)
	d := reclaim(t, s, id)
	if err := s.ActionRetry(ctx, d.Lease, false, holdDelay, "refused"); err != nil {
		t.Fatal(err)
	}
	if at := heldSince(t, dbURL, id); at != nil {
		t.Fatalf("held_since after a retry = %v, want NULL", at)
	}
}

// TestQueueStatsWaitingOnPrerequisiteIsHeld: an action behind its
// prerequisite is held, aged from its creation; once the prerequisite is
// done it is pending, aged from the prerequisite's end.
func TestQueueStatsWaitingOnPrerequisiteIsHeld(t *testing.T) {
	s, dbURL := queued(t)
	id := heldSubmission(t, s, dbURL)
	storetest.Exec(t, dbURL, `UPDATE actions SET after_key = (SELECT key FROM actions WHERE id = $1) WHERE id <> $1`, id)
	got := actionStats(t, s)
	wantStat(t, "held", got[store.QueueHeld], 2, queuedFor)
	if _, ok := got[store.ActionPending]; ok {
		t.Fatalf("actions stats = %+v, want no pending row", got)
	}
	storetest.Exec(t, dbURL, `UPDATE actions SET state = 'done', finished_at = now() - make_interval(secs => $1)
		WHERE id = $2`, (dueFor / 2).Seconds(), id)
	got = actionStats(t, s)
	wantStat(t, "pending", got[store.ActionPending], 1, dueFor/2)
	if _, ok := got[store.QueueHeld]; ok {
		t.Fatalf("actions stats = %+v, want no held row", got)
	}
}

// behindPrerequisite puts the reaction behind the held submission and
// marks the submission done finishedAgo ago with lastError.
func behindPrerequisite(t *testing.T, s *store.Store, dbURL string, finishedAgo time.Duration, lastError string) {
	t.Helper()
	id := heldSubmission(t, s, dbURL)
	storetest.Exec(t, dbURL, `UPDATE actions SET after_key = (SELECT key FROM actions WHERE id = $1) WHERE id <> $1`, id)
	storetest.Exec(t, dbURL, `UPDATE actions SET state = 'done', last_error = $1,
		finished_at = now() - make_interval(secs => $2) WHERE id = $3`, lastError, finishedAgo.Seconds(), id)
}

// TestQueueStatsCancelledPrerequisiteKeepsItsDependantHeld: a
// prerequisite done as cancelled never ran, so its dependant still
// waits by design: held, aged from its creation.
func TestQueueStatsCancelledPrerequisiteKeepsItsDependantHeld(t *testing.T) {
	s, dbURL := queued(t)
	behindPrerequisite(t, s, dbURL, dueFor/2, "cancelled: task closed")
	got := actionStats(t, s)
	wantStat(t, "held", got[store.QueueHeld], 1, queuedFor)
	if _, ok := got[store.ActionPending]; ok {
		t.Fatalf("actions stats = %+v, want no pending row", got)
	}
}

// TestQueueStatsDoneWithErrorPrerequisiteFreesItsDependant: a
// prerequisite done with a last error that is not a cancellation frees
// its dependant: pending.
func TestQueueStatsDoneWithErrorPrerequisiteFreesItsDependant(t *testing.T) {
	s, dbURL := queued(t)
	behindPrerequisite(t, s, dbURL, dueFor/2, "transient: 502")
	got := actionStats(t, s)
	wantStat(t, "pending", got[store.ActionPending], 1, dueFor/2)
	if _, ok := got[store.QueueHeld]; ok {
		t.Fatalf("actions stats = %+v, want no held row", got)
	}
}

// TestQueueStatsDueAfterAnEarlierPrerequisiteEnd: when the prerequisite
// ended before the dependant's next attempt, the dependant is aged from
// its next attempt, the later of the two.
func TestQueueStatsDueAfterAnEarlierPrerequisiteEnd(t *testing.T) {
	s, dbURL := queued(t)
	behindPrerequisite(t, s, dbURL, 2*dueFor, "")
	got := actionStats(t, s)
	wantStat(t, "pending", got[store.ActionPending], 1, dueFor)
	if _, ok := got[store.QueueHeld]; ok {
		t.Fatalf("actions stats = %+v, want no held row", got)
	}
}
