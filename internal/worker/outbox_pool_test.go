package worker

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	dto "github.com/prometheus/client_model/go"
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// poolGuard bounds a wait that only a regression makes long: it fails
// the test instead of hanging it, and never stands in for ordering.
const poolGuard = 30 * time.Second

// gateExecutor performs each action when its gate opens: an action
// without a gate is applied at once. It records the most actions it ever
// saw in flight, and announces each start on started.
type gateExecutor struct {
	mu       sync.Mutex
	gates    map[string]chan struct{}
	done     []string
	inFlight int
	most     int
	started  chan string
	finished chan string
}

func newGateExecutor() *gateExecutor {
	return &gateExecutor{gates: map[string]chan struct{}{}, started: make(chan string, poolQueued),
		finished: make(chan string, poolQueued)}
}

// poolQueued is more actions than any pool test queues.
const poolQueued = 16

func (g *gateExecutor) gate(key string) chan struct{} {
	g.mu.Lock()
	defer g.mu.Unlock()
	c := make(chan struct{})
	g.gates[key] = c
	return c
}

func (g *gateExecutor) Execute(_ context.Context, a action.Action) error {
	g.mu.Lock()
	g.inFlight++
	g.most = max(g.most, g.inFlight)
	gate := g.gates[a.Key]
	g.mu.Unlock()
	g.started <- a.Key
	if gate != nil {
		<-gate
	}
	g.mu.Lock()
	g.inFlight--
	g.done = append(g.done, a.Key)
	g.mu.Unlock()
	g.finished <- a.Key
	return nil
}

func (g *gateExecutor) Recover(context.Context, action.Action) (bool, error) { return false, nil }

func (g *gateExecutor) doneKeys() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.done...)
}

// poolEnv is outboxEnv with g performing every kind the pool tests
// queue, at concurrency.
func poolEnv(t *testing.T, g *gateExecutor, concurrency int) (*env, *Outbox) {
	t.Helper()
	e, o := outboxEnv(t, nil)
	o.Concurrency = concurrency
	o.Executors = map[action.Kind]Executor{action.SubmitTask: g, action.SetRelation: g, action.AskSession: g}
	return e, o
}

// submitKey is the key of the submit action outboxEnv queued.
func submitKey(t *testing.T, e *env) string {
	t.Helper()
	var key string
	storetest.QueryRow(t, e.dbURL, `SELECT key FROM actions WHERE kind = 'submit-task'`, nil, &key)
	return key
}

// finishQueued marks the actions outboxEnv queued (the submission and
// the notice after it) done, leaving the outbox to the test's own.
func (e *env) finishQueued(t *testing.T) {
	t.Helper()
	storetest.Exec(t, e.dbURL, `UPDATE actions SET state = 'done', finished_at = now()`)
}

// queue adds a due action of kind on task id to the submit action's
// inbox row, after the action keyed after ("" for none), and returns its
// key.
func (e *env) queue(t *testing.T, kind action.Kind, id int64, after string) string {
	t.Helper()
	a := action.New(kind, action.Task(id), "")
	storetest.Exec(t, e.dbURL, `INSERT INTO actions (inbox_id, key, kind, target, family, after_key)
		SELECT inbox_id, $1, $2, $3, 'test', $4 FROM actions WHERE kind = 'submit-task'`,
		a.Key, string(a.Kind), string(a.Target), after)
	return a.Key
}

func (e *env) stateOf(t *testing.T, key string) (state string, attempts int, lastErr string) {
	t.Helper()
	storetest.QueryRow(t, e.dbURL, `SELECT state, attempts, last_error FROM actions WHERE key = $1`, []any{key},
		&state, &attempts, &lastErr)
	return state, attempts, lastErr
}

// tickAsync runs one Tick and hands back its claim count; it fails the
// test when the Tick never returns.
func tickAsync(t *testing.T, o *Outbox) func() int {
	t.Helper()
	got := make(chan int, 1)
	go func() {
		n, err := o.Tick(ctx, ctx)
		if err != nil {
			t.Error(err)
		}
		got <- n
	}()
	return func() int {
		t.Helper()
		select {
		case n := <-got:
			return n
		case <-time.After(poolGuard):
			t.Fatal("Tick did not return")
			return 0
		}
	}
}

// await receives the next key from c, an executor's started or
// finished.
func await(t *testing.T, c chan string, what string) string {
	t.Helper()
	select {
	case key := <-c:
		return key
	case <-time.After(poolGuard):
		t.Fatalf("no action %s", what)
		return ""
	}
}

// TestSlowActionDoesNotHoldBackALaterQuickOne: the slow action keeps
// running until the quick one queued after its claim is done, which a
// Tick waiting for its whole batch never lets happen.
func TestSlowActionDoesNotHoldBackALaterQuickOne(t *testing.T) {
	g := newGateExecutor()
	e, o := poolEnv(t, g, testConcurrency)
	slow := submitKey(t, e)
	release := g.gate(slow)
	if n := tickAsync(t, o)(); n != 1 {
		t.Fatalf("first Tick claimed %d, want the slow action alone", n)
	}
	await(t, g.started, "started")
	quick := e.queue(t, action.SetRelation, 1, "")
	if n := tickAsync(t, o)(); n != 1 {
		t.Fatalf("second Tick claimed %d, want the quick action", n)
	}
	if key := await(t, g.finished, "finished"); key != quick {
		t.Fatalf("finished %q first, want %q", key, quick)
	}
	close(release)
	o.Wait()
	if got := g.doneKeys(); len(got) != 2 || got[0] != quick || got[1] != slow {
		t.Fatalf("done in order %v, want the quick action before the slow one", got)
	}
	for _, key := range []string{quick, slow} {
		if st, _, _ := e.stateOf(t, key); st != store.ActionDone {
			t.Fatalf("%s is %s, want done", key, st)
		}
	}
}

// TestPoolNeverExceedsConcurrency: with more actions due than slots, a
// Tick claims only the free slots, and a freed slot claims one more.
func TestPoolNeverExceedsConcurrency(t *testing.T) {
	const concurrency = 2
	g := newGateExecutor()
	e, o := poolEnv(t, g, concurrency)
	e.finishQueued(t)
	releases := map[string]chan struct{}{}
	for id := range int64(4) {
		key := e.queue(t, action.SetRelation, id+1, "")
		releases[key] = g.gate(key)
	}
	if n := tickAsync(t, o)(); n != concurrency {
		t.Fatalf("first Tick claimed %d, want %d", n, concurrency)
	}
	first := await(t, g.started, "started")
	await(t, g.started, "started")
	next := tickAsync(t, o)
	close(releases[first])
	await(t, g.finished, "finished")
	if n := next(); n != 1 {
		t.Fatalf("Tick after one slot freed claimed %d, want 1", n)
	}
	for _, c := range releases {
		select {
		case <-c:
		default:
			close(c)
		}
	}
	o.Wait()
	if g.most != concurrency {
		t.Fatalf("%d actions in flight at most, want %d", g.most, concurrency)
	}
	if n := perform(t, o); n != 1 || len(g.doneKeys()) != 4 {
		t.Fatalf("last Tick claimed %d, %d done; want the fourth action, all done", n, len(g.doneKeys()))
	}
}

// TestAfterKeyHoldsInThePool: an action waits for the one it comes after,
// though a slot is free while that one runs.
func TestAfterKeyHoldsInThePool(t *testing.T) {
	g := newGateExecutor()
	e, o := poolEnv(t, g, testConcurrency)
	e.finishQueued(t)
	first := e.queue(t, action.SetRelation, 1, "")
	second := e.queue(t, action.SetRelation, 2, first)
	release := g.gate(first)
	if n := tickAsync(t, o)(); n != 1 {
		t.Fatalf("first Tick claimed %d, want the first action alone", n)
	}
	await(t, g.started, "started")
	if n := tickAsync(t, o)(); n != 0 {
		t.Fatalf("Tick claimed %d while the first action ran, want 0", n)
	}
	close(release)
	o.Wait()
	if n := perform(t, o); n != 1 {
		t.Fatalf("Tick after the first action claimed %d, want the second", n)
	}
	if got := g.doneKeys(); len(got) != 2 || got[0] != first || got[1] != second {
		t.Fatalf("done in order %v, want %s then %s", got, first, second)
	}
}

// TestFullLongRunningBudgetClaimsTheQuickWrite: while the long-running
// budget is full, a free slot claims the quick write queued after an
// older long-running action and leaves that one due, unattempted and
// undeferred; once the budget frees, the next Tick claims it.
func TestFullLongRunningBudgetClaimsTheQuickWrite(t *testing.T) {
	const concurrency = 2
	g := newGateExecutor()
	e, o := poolEnv(t, g, concurrency)
	slow := submitKey(t, e)
	release := g.gate(slow)
	if n := tickAsync(t, o)(); n != 1 {
		t.Fatalf("first Tick claimed %d, want the submission", n)
	}
	await(t, g.started, "started")
	ask := e.queue(t, action.AskSession, 1, "")
	quick := e.queue(t, action.SetRelation, 2, "")
	if n := tickAsync(t, o)(); n != 1 {
		t.Fatalf("second Tick claimed %d, want the quick write alone", n)
	}
	if key := await(t, g.finished, "finished"); key != quick {
		t.Fatalf("finished %q, want %q", key, quick)
	}
	if st, attempts, msg := e.stateOf(t, ask); st != store.ActionPending || attempts != 0 || msg != "" {
		t.Fatalf("skipped action: %s, %d attempts, %q; want pending, 0, no error", st, attempts, msg)
	}
	if v := testutil.ToFloat64(o.Metrics.Deferred.WithLabelValues(store.QueueActions, LimitLongRunning)); v != 0 {
		t.Fatalf("long-running deferrals = %v, want 0", v)
	}
	close(release)
	o.Wait()
	tickAsync(t, o)()
	o.Wait()
	if st, _, _ := e.stateOf(t, ask); st != store.ActionDone {
		t.Fatalf("ask is %s once the budget freed, want done", st)
	}
}

// TestBatchBeyondTheBudgetDefersTheRest: a Tick with the budget free
// may claim more long-running actions than it has left; the one that
// finds it full is deferred unattempted, and the deferral is counted.
func TestBatchBeyondTheBudgetDefersTheRest(t *testing.T) {
	const concurrency = 2
	g := newGateExecutor()
	e, o := poolEnv(t, g, concurrency)
	slow := submitKey(t, e)
	ask := e.queue(t, action.AskSession, 1, "")
	gates := map[string]chan struct{}{slow: g.gate(slow), ask: g.gate(ask)}
	if n := tickAsync(t, o)(); n != concurrency {
		t.Fatalf("Tick claimed %d, want both long-running actions", n)
	}
	ran := await(t, g.started, "started")
	close(gates[ran])
	o.Wait()
	deferred := ask
	if ran == ask {
		deferred = slow
	}
	if st, attempts, msg := e.stateOf(t, deferred); st != store.ActionPending || attempts != 0 ||
		msg != "long-running budget full" {
		t.Fatalf("over-budget action: %s, %d attempts, %q; want pending, 0, the budget", st, attempts, msg)
	}
	if v := testutil.ToFloat64(o.Metrics.Deferred.WithLabelValues(store.QueueActions, LimitLongRunning)); v != 1 {
		t.Fatalf("long-running deferrals = %v, want 1", v)
	}
	if got := g.doneKeys(); len(got) != 1 || got[0] != ran {
		t.Fatalf("done %v, want %s alone", got, ran)
	}
}

func TestLongRunningBudgetReservesOneSlot(t *testing.T) {
	for concurrency, want := range map[int]int{0: 1, 1: 1, 2: 1, 4: 3} {
		if got := longRunningBudget(concurrency); got != want {
			t.Errorf("longRunningBudget(%d) = %d, want %d", concurrency, got, want)
		}
	}
}

// TestLongRunningKindsAreTheSlowOnes pins the kinds the budget bounds.
func TestLongRunningKindsAreTheSlowOnes(t *testing.T) {
	for _, k := range []action.Kind{action.AskSession, action.ChatSession, action.ReplaceGlobalSession,
		action.SubmitTask, action.CreateBuildTask} {
		if !isLongRunning(k) {
			t.Errorf("%s is not long-running", k)
		}
	}
	for _, k := range []action.Kind{action.CreateTask, action.SetRelation, action.CreateSubtask, action.PostNotice} {
		if isLongRunning(k) {
			t.Errorf("%s is long-running", k)
		}
	}
}

// TestTickClaimsNothingOnceCancelledWithoutASlot: a Tick waiting for a
// slot returns empty when its context ends.
func TestTickClaimsNothingOnceCancelledWithoutASlot(t *testing.T) {
	g := newGateExecutor()
	e, o := poolEnv(t, g, 1)
	release := g.gate(submitKey(t, e))
	if n := tickAsync(t, o)(); n != 1 {
		t.Fatalf("first Tick claimed %d, want 1", n)
	}
	e.queue(t, action.SetRelation, 1, "")
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if n, err := o.Tick(cancelled, ctx); n != 0 || err != nil {
		t.Fatalf("Tick without a slot = %d, %v; want 0, nil", n, err)
	}
	close(release)
	o.Wait()
	if got := g.doneKeys(); len(got) != 1 {
		t.Fatalf("done %v, want the first action alone", got)
	}
}

// TestClaimLatencyIsObservedByKind: a claim observes how long the action
// was due, under its kind.
func TestClaimLatencyIsObservedByKind(t *testing.T) {
	const (
		dueSeconds = 120
		// latencySlack covers the test's own run between the update and the claim.
		latencySlack = 30 * time.Second
	)
	e, o := outboxEnv(t, newProvider())
	storetest.Exec(t, e.dbURL, `UPDATE actions SET next_attempt_at = now() - make_interval(secs => $1)`, dueSeconds)
	perform(t, o)
	if n := testutil.CollectAndCount(o.Metrics.ActionClaimLatency); n != 1 {
		t.Fatalf("%d claim latency series, want 1", n)
	}
	var m dto.Metric
	h := o.Metrics.ActionClaimLatency.WithLabelValues(string(action.SubmitTask))
	if err := h.(prometheus.Metric).Write(&m); err != nil {
		t.Fatal(err)
	}
	count, sum := m.GetHistogram().GetSampleCount(), m.GetHistogram().GetSampleSum()
	if count != 1 || sum < dueSeconds || sum >= dueSeconds+latencySlack.Seconds() {
		t.Fatalf("claim latency %d samples summing %v, want one of about %ds", count, sum, dueSeconds)
	}
}
