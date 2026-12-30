package worker

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/pageview"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func TestReconcileReleasesLeasesAndReportsQueues(t *testing.T) {
	e := newEnv(t)
	e.accept(t, storedDelivery(t, event.SourceTask, nil, implementBody))
	if _, err := e.store.Claim(ctx, "dead", 1, testTTL); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, e.dbURL, `UPDATE inbox SET lease_until = now() - interval '1 second',
		received_at = now() - interval '2 minutes'`)
	r := &Reconciler{Store: e.store, BodyRetention: time.Hour, Metrics: e.metric, Log: logging.New(e.logs, slog.LevelInfo)}
	if err := r.Once(ctx); err != nil {
		t.Fatal(err)
	}
	m := e.metric
	if v := testutil.ToFloat64(m.LeasesExpired.WithLabelValues("inbox")); v != 1 {
		t.Fatalf("expired inbox leases = %v, want 1", v)
	}
	if v := testutil.ToFloat64(m.QueueDepth.WithLabelValues("inbox", "pending")); v != 1 {
		t.Fatalf("inbox pending depth = %v, want 1", v)
	}
	if v := testutil.ToFloat64(m.QueueOldest.WithLabelValues("inbox", "pending")); v < (2 * time.Minute).Seconds() {
		t.Fatalf("inbox oldest age = %v, want at least 120s", v)
	}
	if v := testutil.ToFloat64(m.QueueDepth.WithLabelValues("actions", "ambiguous")); v != 0 {
		t.Fatalf("empty state depth = %v, want 0", v)
	}
	if testutil.ToFloat64(m.Reconciles.WithLabelValues(ReconcileOK)) != 1 || testutil.ToFloat64(m.ReconcileLastSuccess) == 0 {
		t.Fatal("successful run not recorded")
	}
	e.store.Close()
	if err := r.Once(ctx); err == nil {
		t.Fatal("reconcile on a closed store succeeded")
	}
	if testutil.ToFloat64(m.Reconciles.WithLabelValues(ReconcileError)) != 1 {
		t.Fatal("failed run not counted")
	}
}

func TestReconcileStopsCountingOldDeadLetters(t *testing.T) {
	e := newEnv(t)
	e.accept(t, storedDelivery(t, event.SourceTask, nil, implementBody))
	e.tasks.tasks[implementTaskID] = eligible()
	e.proc.Tasks = fixedTask{}
	e.tick(t)
	storetest.Exec(t, e.dbURL, `UPDATE actions SET state = 'failed', last_error = 'permanent: 422',
		created_at = now() - interval '4 hours', finished_at = now() - interval '2 hours'`)
	failed := e.metric.QueueDepth.WithLabelValues("actions", "failed")
	oldest := e.metric.QueueOldest.WithLabelValues("actions", "failed")
	r := &Reconciler{Store: e.store, DeadLetterRetention: 3 * time.Hour, Metrics: e.metric, Log: logging.New(e.logs, slog.LevelInfo)}
	if err := r.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if v := testutil.ToFloat64(failed); v != 2 {
		t.Fatalf("failed depth within retention = %v, want both dead letters", v)
	}
	if v := testutil.ToFloat64(oldest); v < (4 * time.Hour).Seconds() {
		t.Fatalf("failed oldest age within retention = %v, want at least 4h", v)
	}
	r.DeadLetterRetention = time.Hour
	if err := r.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if v := testutil.ToFloat64(failed); v != 0 {
		t.Fatalf("failed depth past retention = %v, want 0", v)
	}
	if v := testutil.ToFloat64(oldest); v != 0 {
		t.Fatalf("failed oldest age past retention = %v, want 0", v)
	}
}

// countingPass counts its runs and fails with err.
type countingPass struct {
	runs int
	err  error
}

func (p *countingPass) Once(context.Context) error {
	p.runs++
	return p.err
}

func TestReconcileRunsEveryPassAndReportsAFailure(t *testing.T) {
	e := newEnv(t)
	failing, next := &countingPass{err: errors.New("kelos unavailable")}, &countingPass{}
	r := &Reconciler{Store: e.store, Passes: []Pass{failing, next}, Metrics: e.metric, Log: logging.New(e.logs, slog.LevelInfo)}
	err := r.Once(ctx)
	if err == nil || err.Error() != "kelos unavailable" || failing.runs != 1 || next.runs != 1 {
		t.Fatalf("Once = %v with runs %d/%d; want the pass error after both ran", err, failing.runs, next.runs)
	}
	if testutil.ToFloat64(e.metric.Reconciles.WithLabelValues(ReconcileError)) != 1 {
		t.Fatal("the failed pass was not counted")
	}
}

func TestReconcilePrunesBuiltTasks(t *testing.T) {
	e := newEnv(t)
	e.accept(t, storedDelivery(t, event.SourceTask, nil, implementBody))
	e.tasks.tasks[implementTaskID] = eligible()
	e.proc.Tasks = fixedTask{}
	e.tick(t)
	storetest.Exec(t, e.dbURL, `UPDATE runs SET state = 'finished', updated_at = now() - interval '2 hours'`)
	storetest.Exec(t, e.dbURL, `UPDATE inbox SET body = NULL`)
	r := &Reconciler{Store: e.store, BodyRetention: time.Hour, Metrics: e.metric, Log: logging.New(e.logs, slog.LevelInfo)}
	if err := r.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM runs WHERE task IS NULL`); n != 1 {
		t.Fatal("the finished run kept its Task past retention")
	}
	if v := testutil.ToFloat64(e.metric.BodiesPruned); v != 1 {
		t.Fatalf("pruned %v, want the one Task", v)
	}
}

func TestReconcilePrunesTasksWhenBodyPruneFails(t *testing.T) {
	e := newEnv(t)
	e.accept(t, storedDelivery(t, event.SourceTask, nil, implementBody))
	e.tasks.tasks[implementTaskID] = eligible()
	e.proc.Tasks = fixedTask{}
	e.tick(t)
	storetest.Exec(t, e.dbURL, `UPDATE runs SET state = 'finished', updated_at = now() - interval '2 hours'`)
	storetest.Exec(t, e.dbURL, `CREATE FUNCTION refuse_body_prune() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'body prune refused'; END $$`)
	storetest.Exec(t, e.dbURL, `CREATE TRIGGER refuse_body_prune BEFORE UPDATE OF body ON inbox
		FOR EACH STATEMENT EXECUTE FUNCTION refuse_body_prune()`)
	r := &Reconciler{Store: e.store, BodyRetention: time.Hour, Metrics: e.metric, Log: logging.New(e.logs, slog.LevelInfo)}
	if err := r.Once(ctx); err == nil || !strings.Contains(err.Error(), "body prune refused") {
		t.Fatalf("Once = %v, want the body prune's error", err)
	}
	if n := e.count(t, `SELECT count(*) FROM runs WHERE task IS NULL`); n != 1 {
		t.Fatal("a failed body prune kept the finished run's Task past retention")
	}
}

// orphanedClaims queues an implementation run whose submission was then
// dead-lettered: its claim actions wait for it for ever.
func orphanedClaims(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.accept(t, storedDelivery(t, event.SourceTask, nil, implementBody))
	e.tasks.tasks[implementTaskID] = eligible()
	e.proc.Tasks = fixedTask{}
	e.tick(t)
	if n := e.count(t, `SELECT count(*) FROM actions WHERE after_key <> '' AND state = 'pending'`); n == 0 {
		t.Fatal("the implementation queued no claim action")
	}
	storetest.Exec(t, e.dbURL, `UPDATE actions SET state = 'failed' WHERE kind = 'submit-task'`)
	return e
}

func TestReconcileCancelsTheDependentsOfADeadLetteredAction(t *testing.T) {
	e := orphanedClaims(t)
	r := &Reconciler{Store: e.store, Metrics: e.metric, Log: logging.New(e.logs, slog.LevelInfo)}
	if err := r.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM actions WHERE after_key <> '' AND state = 'pending'`); n != 0 {
		t.Fatalf("%d claim actions still wait for the dead-lettered submission", n)
	}
	if n := e.count(t, `SELECT count(*) FROM actions WHERE state = 'done' AND last_error LIKE 'cancelled: waited for %'`); n == 0 {
		t.Fatal("no dependent recorded cancelled")
	}
}

// TestReconcileKeepsUpkeepWhenCancelOrphansFails: a failing orphan
// cancellation is reported, and the queue gauges and the prunes still run.
func TestReconcileKeepsUpkeepWhenCancelOrphansFails(t *testing.T) {
	e := orphanedClaims(t)
	storetest.Exec(t, e.dbURL, `UPDATE runs SET state = 'finished', updated_at = now() - interval '2 hours'`)
	storetest.Exec(t, e.dbURL, `CREATE FUNCTION refuse_cancel() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'orphan cancel refused'; END $$`)
	storetest.Exec(t, e.dbURL, `CREATE TRIGGER refuse_cancel BEFORE UPDATE ON actions FOR EACH ROW
		WHEN (NEW.last_error LIKE 'cancelled: waited for %') EXECUTE FUNCTION refuse_cancel()`)
	r := &Reconciler{Store: e.store, BodyRetention: time.Hour, Metrics: e.metric, Log: logging.New(e.logs, slog.LevelInfo)}
	if err := r.Once(ctx); err == nil || !strings.Contains(err.Error(), "orphan cancel refused") {
		t.Fatalf("Once = %v, want the orphan cancellation's error", err)
	}
	if n := e.count(t, `SELECT count(*) FROM runs WHERE task IS NULL`); n != 1 {
		t.Fatal("a failed orphan cancellation skipped the Task prune")
	}
	if v := testutil.ToFloat64(e.metric.QueueDepth.WithLabelValues("actions", "failed")); v != 1 {
		t.Fatalf("failed actions depth = %v, want 1: the queue gauges were skipped", v)
	}
}

// oldSession stores a session of task 5 last written two hours ago.
func oldSession(t *testing.T, e *env) {
	t.Helper()
	storetest.Exec(t, e.dbURL, `INSERT INTO agent_sessions (task_uid, task_key, run_name, session_id, body, bytes,
		sha256, updated_at) VALUES ('ab-1', 5, 'r', gen_random_uuid(), 'x', 1, sha256('x'), now() - interval '2 hours')`)
}

func TestReconcilePrunesSessionsPastTheirRetention(t *testing.T) {
	e := newEnv(t)
	oldSession(t, e)
	r := &Reconciler{Store: e.store, SessionRetention: time.Hour, Metrics: e.metric,
		Log: logging.New(e.logs, slog.LevelInfo)}
	if err := r.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM agent_sessions`); n != 0 {
		t.Fatalf("%d sessions left past their retention, want 0", n)
	}
	if v := testutil.ToFloat64(e.metric.SessionsPruned); v != 1 {
		t.Fatalf("agent_sessions_pruned_total %v, want 1", v)
	}
}

func TestReconcileKeepsSessionsWithoutARetention(t *testing.T) {
	e := newEnv(t)
	oldSession(t, e)
	r := &Reconciler{Store: e.store, BodyRetention: time.Minute, Metrics: e.metric,
		Log: logging.New(e.logs, slog.LevelInfo)}
	if err := r.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM agent_sessions`); n != 1 {
		t.Fatalf("%d sessions, want the one kept", n)
	}
}

func TestReconcilePrunesSessionsWhenBodyPruneFails(t *testing.T) {
	e := newEnv(t)
	oldSession(t, e)
	storetest.Exec(t, e.dbURL, `CREATE FUNCTION refuse_body_prune() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'body prune refused'; END $$`)
	storetest.Exec(t, e.dbURL, `CREATE TRIGGER refuse_body_prune BEFORE UPDATE OF body ON inbox
		FOR EACH STATEMENT EXECUTE FUNCTION refuse_body_prune()`)
	r := &Reconciler{Store: e.store, BodyRetention: time.Hour, SessionRetention: time.Hour, Metrics: e.metric,
		Log: logging.New(e.logs, slog.LevelInfo)}
	if err := r.Once(ctx); err == nil || !strings.Contains(err.Error(), "body prune refused") {
		t.Fatalf("Once = %v, want the body prune's error", err)
	}
	if n := e.count(t, `SELECT count(*) FROM agent_sessions`); n != 0 {
		t.Fatalf("%d sessions left past their retention after a failed body prune, want 0", n)
	}
}

// TestReconcilePrunesAskDeliveriesPastTheGrace: an ask delivery
// answered past store.AskUploadGrace is deleted; one answered within it
// and an unanswered one stay.
func TestReconcilePrunesAskDeliveriesPastTheGrace(t *testing.T) {
	e := newEnv(t)
	storetest.Exec(t, e.dbURL, `INSERT INTO ask_deliveries (key, task_key, request, session, variant, answered_at)
		VALUES ('ask/a/5/k1', 5, 'k1', 'a', 'x', now() - make_interval(secs => $1)),
			('ask/b/5/k1', 5, 'k1', 'b', 'x', now()), ('ask/c/5/k1', 5, 'k1', 'c', 'x', NULL)`,
		(store.AskUploadGrace + time.Minute).Seconds())
	r := &Reconciler{Store: e.store, Metrics: e.metric, Log: logging.New(e.logs, slog.LevelInfo)}
	if err := r.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM ask_deliveries WHERE key IN ('ask/b/5/k1', 'ask/c/5/k1')`); n != 2 {
		t.Fatalf("%d of the deliveries within the grace or unanswered kept, want 2", n)
	}
	if n := e.count(t, `SELECT count(*) FROM ask_deliveries`); n != 2 {
		t.Fatalf("%d deliveries left, want the one past the grace deleted", n)
	}
}

// TestReconcileSettlesAnOlderWorkersReply: an unanswered ask delivery
// whose reply an older worker recorded past store.AskUploadGrace ago is
// answered as of that reply, then pruned in the same reconciliation.
func TestReconcileSettlesAnOlderWorkersReply(t *testing.T) {
	e := newEnv(t)
	storetest.Exec(t, e.dbURL, `INSERT INTO ask_deliveries (key, task_key, request, session, variant)
		VALUES ('ask/a/5/k1', 5, 'k1', 'a', 'x')`)
	if err := e.store.RecordKeyedEntry(ctx, store.TranscriptEntry{TaskID: 5, Key: "ask/a/5/k1",
		Source: store.SourceGordon, Kind: store.KindAgentReply, Body: "Because."}); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, e.dbURL, `UPDATE transcript_entries SET at = now() - make_interval(secs => $1)
		WHERE key = 'ask/a/5/k1'`, (store.AskUploadGrace + time.Minute).Seconds())
	r := &Reconciler{Store: e.store, Metrics: e.metric, Log: logging.New(e.logs, slog.LevelInfo)}
	if err := r.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM ask_deliveries`); n != 0 {
		t.Fatalf("%d deliveries left, want the settled one pruned", n)
	}
}

// TestReconcileSkipsTheAskPruneWhenTheSettleFails: a settle that fails
// fails the reconciliation with its error, and the deliveries past the
// grace are not pruned on an unsettled table.
func TestReconcileSkipsTheAskPruneWhenTheSettleFails(t *testing.T) {
	e := newEnv(t)
	storetest.Exec(t, e.dbURL, `INSERT INTO ask_deliveries (key, task_key, request, session, variant, answered_at)
		VALUES ('ask/a/5/k1', 5, 'k1', 'a', 'x', now() - make_interval(secs => $1))`,
		(store.AskUploadGrace + time.Minute).Seconds())
	storetest.Exec(t, e.dbURL, `CREATE FUNCTION refuse_ask_settle() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'ask settle refused'; END $$`)
	storetest.Exec(t, e.dbURL, `CREATE TRIGGER refuse_ask_settle BEFORE UPDATE ON ask_deliveries
		FOR EACH STATEMENT EXECUTE FUNCTION refuse_ask_settle()`)
	r := &Reconciler{Store: e.store, Metrics: e.metric, Log: logging.New(e.logs, slog.LevelInfo)}
	if err := r.Once(ctx); err == nil || !strings.Contains(err.Error(), "ask settle refused") {
		t.Fatalf("Once = %v, want the settle's error", err)
	}
	if n := e.count(t, `SELECT count(*) FROM ask_deliveries`); n != 1 {
		t.Fatalf("%d deliveries left, want the one past the grace kept unpruned", n)
	}
}

// TestReconcilePrunesPageViewsPastTheirRetention: the days past
// pageview.RetentionDays before the clock's day are deleted, the last
// one kept stays.
func TestReconcilePrunesPageViewsPastTheirRetention(t *testing.T) {
	e := newEnv(t)
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	storetest.Exec(t, e.dbURL, `INSERT INTO page_views (route, day, views) VALUES
		('/help', $1::date - $2::int, 3), ('/help', $1::date - $2::int + 1, 4)`,
		now.Format(time.DateOnly), pageview.RetentionDays)
	r := &Reconciler{Store: e.store, Metrics: e.metric, Log: logging.New(e.logs, slog.LevelInfo),
		Now: func() time.Time { return now }}
	if err := r.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM page_views WHERE views = 4`); n != 1 {
		t.Fatalf("%d kept days, want the last one kept", n)
	}
	if n := e.count(t, `SELECT count(*) FROM page_views`); n != 1 {
		t.Fatalf("%d page view days left, want 1", n)
	}
}
