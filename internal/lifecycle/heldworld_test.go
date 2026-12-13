package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/submit"
	"github.com/sperano/gordon/internal/transcript"
	"github.com/sperano/gordon/internal/worker"
)

// The held-run world: the gordon project's task heldID, imported from
// Vikunja with the agent claude-opus, whose run waits behind the variant
// limit of one.
const (
	heldID        = 1624
	heldTTL       = time.Minute
	heldBusyDelay = 5 * time.Minute
	// maxDrainTicks bounds a drain: a loop of actions would never end.
	maxDrainTicks = 20
	otherTask     = "other-1"
)

type noPRs struct{}

func (noPRs) PullRequest(context.Context, string, int, bool) (event.PullRequest, error) {
	return event.PullRequest{}, errors.New("no pull requests here")
}

// heldWorld is a worker with every executor the held run's lifecycle
// takes, against Postgres and a fake Kelos.
type heldWorld struct {
	store *store.Store
	dbURL string
	kelos *kelostest.Server
	api   *kelos.Client
	proc  *worker.Processor
	out   *worker.Outbox
	holds *Holds
	m     *metrics.Metrics
	log   *slog.Logger
	// gordonID is the held task's Gordon id, its row's: a legacy task,
	// its runs on kelos/vikunja-<id>.
	gordonID int64
}

func newHeldWorld(t *testing.T) *heldWorld {
	t.Helper()
	s, dbURL := storetest.Open(t)
	srv := kelostest.New(route.KelosNamespace)
	t.Cleanup(srv.Close)
	w := &heldWorld{store: s, dbURL: dbURL, kelos: srv, m: metrics.New(),
		log: logging.New(&bytes.Buffer{}, slog.LevelDebug), gordonID: storetest.LegacyTaskGordonID(t, dbURL, heldID, "gordon")}
	storetest.Exec(t, dbURL, `UPDATE tasks SET agent = 'claude-opus', title = 'Ship it' WHERE id = $1`, w.gordonID)
	w.api = &kelos.Client{BaseURL: srv.URL, Namespace: route.KelosNamespace, HTTP: srv.Client()}
	routing := profile.Defaults()
	cfg := dispatchFixture(t)
	cfg.Limits = dispatch.Limits{Default: 1}
	backoff := worker.Backoff{Base: time.Second, Max: time.Minute}
	w.proc = &worker.Processor{Store: s, Router: route.Router{Config: routing},
		State: worker.StateReader{Config: routing, Tasks: worker.KeyedTasks{Config: routing, Gordon: s},
			Thread: w.thread(routing), PRs: noPRs{}, Defaults: s},
		Tasks: dispatch.Preparer{Builder: dispatch.Builder{Routing: routing, Config: cfg}},
		Owner: "w", Concurrency: 4, LeaseTTL: heldTTL, MaxAttempts: 3, Backoff: backoff,
		Projects: &worker.Limiter{}, DeferDelay: time.Second, Metrics: w.m, Log: w.log}
	w.holds = &Holds{Store: s}
	vik := &Executor{Policy: routing.Policy, Agents: []string{"claude-opus"}, Runs: s, Lock: s, Notices: s,
		Thread: w.thread(routing), Namespace: route.KelosNamespace, Gordon: s, Tasks: s, Starts: s}
	ex := map[action.Kind]worker.Executor{
		action.SubmitTask: &submit.Executor{Runs: s, Kelos: w.api, Limits: cfg.Limits, BusyDelay: heldBusyDelay,
			Holds: w.holds, Metrics: w.m, Log: w.log},
		action.CancelRun: &submit.Canceller{Store: s, Kelos: w.api},
	}
	for _, k := range []action.Kind{action.AddLabel, action.RemoveLabel, action.MoveBucket, action.PostNotice} {
		ex[k] = vik
	}
	w.out = &worker.Outbox{Store: s, Executors: ex, Owner: "w", Concurrency: 8, LeaseTTL: heldTTL, MaxAttempts: 3,
		Backoff: backoff, Providers: &worker.Limiter{}, Projects: &worker.Limiter{}, DeferDelay: time.Second,
		NoExecutorDelay: time.Hour, Metrics: w.m, Log: w.log}
	w.kelos.Put(kelos.Task{Metadata: kelos.Metadata{Name: otherTask, Labels: map[string]string{dispatch.VariantLabel: "claude-opus"}},
		Spec:   kelos.Spec{Prompt: "x", Worker: &kelos.Worker{Type: "claude-code", WorkspaceRef: &kelos.Ref{Name: "vigie"}}},
		Status: &kelos.Status{Phase: kelos.PhaseRunning}})
	return w
}

func dispatchFixture(t *testing.T) dispatch.Config {
	t.Helper()
	b, err := os.ReadFile("../dispatch/testdata/hollingsworth.json")
	if err != nil {
		t.Fatal(err)
	}
	var c dispatch.Config
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// command stores the owner's command name on task heldID, keyed key,
// and decides it.
func (w *heldWorld) command(t *testing.T, name event.CommandName, key string) {
	t.Helper()
	body, err := json.Marshal(event.Command{Key: key, Task: heldID, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.store.Accept(ctx, store.Delivery{Source: event.SourceCommand, DeliveryKey: ev.DeliveryKey,
		RequestKey: ev.RequestKey, Kind: ev.Kind, Scope: ev.Scope(), Headers: map[string]string{}, Body: body}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.proc.Tick(ctx, ctx); err != nil {
		t.Fatal(err)
	}
}

// labels are the held task's labels.
func (w *heldWorld) labels(t *testing.T) []store.TaskLabel {
	t.Helper()
	g, ok, err := w.store.GordonTaskByKey(ctx, heldID)
	if err != nil || !ok {
		t.Fatalf("held task: %v, found %v", err, ok)
	}
	return g.Labels
}

// drain performs actions until none is due, the orphans of a
// dead-lettered or cancelled action cancelled between passes.
func (w *heldWorld) drain(t *testing.T) {
	t.Helper()
	for range maxDrainTicks {
		if _, err := w.store.CancelOrphans(ctx); err != nil {
			t.Fatal(err)
		}
		n, err := w.out.Tick(ctx, ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
	t.Fatal("actions still due after the drain")
}

// retry makes every deferred action due again: the next 30s retry.
func (w *heldWorld) retry(t *testing.T) {
	t.Helper()
	storetest.Exec(t, w.dbURL, `UPDATE actions SET next_attempt_at = now() WHERE state IN ('pending', 'ambiguous')`)
	w.drain(t)
}

func (w *heldWorld) runName() string {
	return run.Identity{Family: run.TaskImplement, Project: "gordon", Variant: "claude-opus", TaskID: heldID}.
		Keyed(run.TaskKey{GordonID: w.gordonID, VikunjaBranch: true}).Name()
}

// storeThread is the tasks' threads in the store: read through the
// transcript, recorded in the store.
type storeThread struct {
	transcript.Thread
	*store.Store
}

// thread is the world's task threads, in its store.
func (w *heldWorld) thread(routing profile.Config) storeThread {
	return storeThread{transcript.Thread{Store: w.store, Service: routing.Policy.VikunjaServiceUser}, w.store}
}

// queuedNotices are the hold notices on the task's thread.
func (w *heldWorld) queuedNotices(t *testing.T) []string {
	t.Helper()
	rs, err := w.store.TaskThread(context.Background(), heldID)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range rs {
		if r.Kind == store.KindNotice && strings.Contains(r.Body, "KELOS TASK `"+w.runName()+"` WAITS IN LINE") {
			out = append(out, r.Body)
		}
	}
	return out
}

func (w *heldWorld) submitState(t *testing.T) string {
	t.Helper()
	var st string
	storetest.QueryRow(t, w.dbURL, `SELECT state FROM actions WHERE kind = 'submit-task'`, nil, &st)
	return st
}

// held defers the run once: one notice, no label, no Task.
func (w *heldWorld) held(t *testing.T) {
	t.Helper()
	w.command(t, event.CommandStart, "start-1")
	w.drain(t)
	if got := w.labels(t); len(got) != 0 {
		t.Fatalf("labels of the held task %v, want none", got)
	}
	want := notice.QueuedText("", notice.Hold{Run: w.runName(), Reason: notice.HoldLimit, Variant: "claude-opus",
		Running: 1, Limit: 1})
	if ns := w.queuedNotices(t); len(ns) != 1 || !strings.HasPrefix(ns[0], want) {
		t.Fatalf("hold notices %q, want one starting %q", ns, want)
	}
	if st := w.submitState(t); st != store.ActionPending || len(w.kelos.Creates()) != 0 {
		t.Fatalf("held submission %s with %d creates, want pending and none", st, len(w.kelos.Creates()))
	}
}

// TestRunDeferredThenSubmitted: a held run's task gets one notice however
// often the submission is deferred again (a busier variant included);
// once its Task is created, no label goes on: neither queued nor in
// progress.
func TestRunDeferredThenSubmitted(t *testing.T) {
	w := newHeldWorld(t)
	w.held(t)
	w.retry(t)
	w.kelos.Put(kelos.Task{Metadata: kelos.Metadata{Name: "other-2", Labels: map[string]string{dispatch.VariantLabel: "claude-opus"}},
		Spec:   kelos.Spec{Prompt: "x", Worker: &kelos.Worker{Type: "claude-code", WorkspaceRef: &kelos.Ref{Name: "vigie"}}},
		Status: &kelos.Status{Phase: kelos.PhaseRunning}})
	w.retry(t) // runs 2 of 1 now: the same hold
	if ns := w.queuedNotices(t); len(ns) != 1 {
		t.Fatalf("%d hold notices after three deferrals, want one", len(ns))
	}
	w.kelos.SetPhase(otherTask, kelos.PhaseSucceeded)
	w.kelos.SetPhase("other-2", kelos.PhaseSucceeded)
	w.retry(t)
	if st := w.submitState(t); st != store.ActionDone || len(w.kelos.Creates()) != 1 {
		t.Fatalf("submission %s with %d creates, want done and one", st, len(w.kelos.Creates()))
	}
	if got := w.labels(t); len(got) != 0 {
		t.Fatalf("labels of the started task %v, want none", got)
	}
	if ns := w.queuedNotices(t); len(ns) != 1 {
		t.Fatalf("%d hold notices after the start, want the one", len(ns))
	}
}

// TestRunDeferredThenCancelled: a held run whose task the owner cancels
// is cancelled before any Task, and no Task is created once the slot
// frees.
func TestRunDeferredThenCancelled(t *testing.T) {
	w := newHeldWorld(t)
	w.held(t)
	w.command(t, event.CommandCancel, "cancel-1")
	w.drain(t)
	if st, rs := w.submitState(t), w.runState(t); st != store.ActionDone || rs != store.RunFinished || len(w.kelos.Creates()) != 0 {
		t.Fatalf("cancelled run %s, submission %s, %d creates; want finished, done, none", rs, st, len(w.kelos.Creates()))
	}
	if got := w.labels(t); len(got) != 0 {
		t.Fatalf("labels of the cancelled task %v, want none", got)
	}
	w.kelos.SetPhase(otherTask, kelos.PhaseSucceeded)
	w.retry(t)
	if got := w.labels(t); len(got) != 0 || len(w.kelos.Creates()) != 0 {
		t.Fatalf("after the slot freed: labels %v, %d creates; want none", got, len(w.kelos.Creates()))
	}
}

// TestRunDeferredThenDeadLettered: a held run whose submission is
// refused for good is finished by the observer, with no label written.
func TestRunDeferredThenDeadLettered(t *testing.T) {
	w := newHeldWorld(t)
	w.held(t)
	w.kelos.Admit = func(kelos.Task) error { return errors.New("profile default does not grant Secrets x") }
	w.kelos.SetPhase(otherTask, kelos.PhaseSucceeded)
	w.retry(t)
	if st := w.submitState(t); st != store.ActionFailed {
		t.Fatalf("refused submission %s, want failed", st)
	}
	obs := &submit.Observer{Store: w.store, Kelos: w.api, Metrics: w.m, Log: w.log}
	if err := obs.Once(ctx); err != nil {
		t.Fatal(err)
	}
	w.drain(t)
	if got, rs := w.labels(t), w.runState(t); len(got) != 0 || rs != store.RunFinished {
		t.Fatalf("dead-lettered run %s, labels %v; want finished, none", rs, got)
	}
}

func (w *heldWorld) runState(t *testing.T) string {
	t.Helper()
	var st string
	storetest.QueryRow(t, w.dbURL, `SELECT state FROM runs WHERE name = $1`, []any{w.runName()}, &st)
	return st
}
