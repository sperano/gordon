package store_test

import (
	"testing"
	"time"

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
