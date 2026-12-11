package store_test

import (
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// longOpen reads LongOpenChecks.
func longOpen(t *testing.T, s *store.Store) [2]int64 {
	t.Helper()
	review, other, err := s.LongOpenChecks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return [2]int64{review, other}
}

// TestLongOpenChecks: only checks started more than the threshold ago
// and read recently count, by kind; a new read replaces a pull request's
// checks (none: clears them), and prune drops the stale rows.
func TestLongOpenChecks(t *testing.T) {
	s, dbURL := storetest.Open(t)
	old := time.Now().Add(-store.CheckOpenThreshold - time.Minute)
	young := time.Now().Add(-time.Minute)
	if err := s.RecordUnfinishedChecks(ctx, "sperano/gordon", 1, "abc", []store.UnfinishedCheck{
		{Name: "review/pr-challenger", Started: old}, {Name: "test", Started: old}, {Name: "lint", Started: young},
		{Name: "test", Started: young}}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordUnfinishedChecks(ctx, "sperano/gordon", 2, "def", []store.UnfinishedCheck{
		{Name: "review/idiomatic-go", Started: old}}); err != nil {
		t.Fatal(err)
	}
	if got := longOpen(t, s); got != [2]int64{2, 1} {
		t.Fatalf("LongOpenChecks = %v, want 2 review checks and 1 other", got)
	}
	if err := s.RecordUnfinishedChecks(ctx, "sperano/gordon", 1, "ghi", nil); err != nil {
		t.Fatal(err)
	}
	if got := longOpen(t, s); got != [2]int64{1, 0} {
		t.Fatalf("LongOpenChecks after #1 read none = %v, want #2's review check", got)
	}
	storetest.Exec(t, dbURL, `UPDATE unfinished_check_runs SET read_at = now() - make_interval(secs => $1)`,
		(store.CheckReadFreshness + time.Minute).Seconds())
	if got := longOpen(t, s); got != [2]int64{0, 0} {
		t.Fatalf("LongOpenChecks of a stale read = %v, want none", got)
	}
	if n, err := s.PruneUnfinishedChecks(ctx); err != nil || n != 1 {
		t.Fatalf("PruneUnfinishedChecks = %d, %v; want the stale row", n, err)
	}
}

// TestGrantWorkerUnfinishedChecks: the worker role records, counts and
// prunes the unfinished checks.
func TestGrantWorkerUnfinishedChecks(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if err := ws.RecordUnfinishedChecks(ctx, "sperano/gordon", 1, "abc", []store.UnfinishedCheck{
		{Name: "test", Started: time.Now()}}); err != nil {
		t.Fatalf("worker RecordUnfinishedChecks: %v", err)
	}
	if err := ws.RecordUnfinishedChecks(ctx, "sperano/gordon", 1, "abc", nil); err != nil {
		t.Fatalf("worker RecordUnfinishedChecks replacing: %v", err)
	}
	if _, _, err := ws.LongOpenChecks(ctx); err != nil {
		t.Fatalf("worker LongOpenChecks: %v", err)
	}
	if _, err := ws.PruneUnfinishedChecks(ctx); err != nil {
		t.Fatalf("worker PruneUnfinishedChecks: %v", err)
	}
}
