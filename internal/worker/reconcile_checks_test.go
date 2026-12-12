package worker

import (
	"log/slog"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestReconcileReportsLongOpenChecksAndPrunesStaleOnes: each pass sets
// the gauge of check runs open too long, by kind, and deletes the rows
// no read renewed lately.
func TestReconcileReportsLongOpenChecksAndPrunesStaleOnes(t *testing.T) {
	e := newEnv(t)
	old := time.Now().Add(-store.CheckOpenThreshold - time.Minute)
	if err := e.store.RecordUnfinishedChecks(ctx, "sperano/gordon", 1, "abc", []store.UnfinishedCheck{
		{Name: "review/pr-challenger", Started: old}, {Name: "review/idiomatic-go", Started: old},
		{Name: "test", Started: old}}); err != nil {
		t.Fatal(err)
	}
	if err := e.store.RecordUnfinishedChecks(ctx, "sperano/gordon", 2, "def", []store.UnfinishedCheck{
		{Name: "test", Started: old}}); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, e.dbURL, `UPDATE unfinished_check_runs SET read_at = now() - make_interval(secs => $1)
		WHERE number = 2`, (store.CheckReadFreshness + time.Minute).Seconds())
	r := &Reconciler{Store: e.store, Metrics: e.metric, Log: logging.New(e.logs, slog.LevelInfo)}
	if err := r.Once(ctx); err != nil {
		t.Fatal(err)
	}
	review := testutil.ToFloat64(e.metric.LongOpenChecks.WithLabelValues(metrics.CheckKindReview))
	other := testutil.ToFloat64(e.metric.LongOpenChecks.WithLabelValues(metrics.CheckKindOther))
	if review != 2 || other != 1 {
		t.Fatalf("check runs open too long: review %v, other %v; want 2 and 1 (the stale read not counted)",
			review, other)
	}
	if n := e.count(t, `SELECT count(*) FROM unfinished_check_runs`); n != 3 {
		t.Fatalf("%d unfinished checks left, want #1's 3: the stale row pruned", n)
	}
}
