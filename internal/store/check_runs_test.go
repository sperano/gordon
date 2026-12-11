package store_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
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
	if err := s.RecordUnfinishedChecks(ctx, "sperano/gordon", 1, "ghi", []store.UnfinishedCheck{
		{Name: "test", Started: old}}); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE unfinished_check_runs SET read_at = now() - make_interval(secs => $1)
		WHERE number = 2`, (store.CheckReadFreshness + time.Minute).Seconds())
	if got := longOpen(t, s); got != [2]int64{0, 1} {
		t.Fatalf("LongOpenChecks with #2 read long ago = %v, want #1's fresh check only", got)
	}
	if n, err := s.PruneUnfinishedChecks(ctx); err != nil || n != 1 {
		t.Fatalf("PruneUnfinishedChecks = %d, %v; want the stale row", n, err)
	}
	var left string
	storetest.QueryRow(t, dbURL, `SELECT string_agg(repository || '#' || number || ' ' || name, ',' ORDER BY number, name)
		FROM unfinished_check_runs`, nil, &left)
	if want := "sperano/gordon#1 test"; left != want {
		t.Fatalf("rows after prune %v, want %v: the fresh row kept", left, want)
	}
}

// TestRecordUnfinishedChecksSerializesAPullRequest: a replace waits for
// another write of the same pull request's rows, then replaces them
// whole, so two reads are never mixed.
func TestRecordUnfinishedChecksSerializesAPullRequest(t *testing.T) {
	s, dbURL := storetest.Open(t)
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('sperano/gordon#1', 0))`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- s.RecordUnfinishedChecks(ctx, "sperano/gordon", 1, "new", []store.UnfinishedCheck{
			{Name: "lint", Started: time.Now()}})
	}()
	waitForAdvisoryWaiter(t, tx)
	if _, err := tx.Exec(ctx, `INSERT INTO unfinished_check_runs (repository, number, name, head_sha, started_at)
		VALUES ('sperano/gordon', 1, 'test', 'old', now())`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var left string
	storetest.QueryRow(t, dbURL, `SELECT string_agg(head_sha || ' ' || name, ',' ORDER BY name)
		FROM unfinished_check_runs`, nil, &left)
	if want := "new lint"; left != want {
		t.Fatalf("rows %v, want %v: the later read's alone", left, want)
	}
}

// maxLockPolls bounds the polls for a session waiting on an advisory lock.
const maxLockPolls = 10000

// waitForAdvisoryWaiter polls pg_locks until a session waits on an
// advisory lock.
func waitForAdvisoryWaiter(t *testing.T, tx pgx.Tx) {
	t.Helper()
	for range maxLockPolls {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted`).
			Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
	}
	t.Fatal("no session waited on the pull request's lock")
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
