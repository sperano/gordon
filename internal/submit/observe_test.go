package submit

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func (e *env) observer() *Observer {
	return &Observer{Store: e.store, Kelos: e.api, Metrics: e.metrics, Log: logging.New(e.logs, slog.LevelDebug)}
}

func (e *env) observe(t *testing.T) {
	t.Helper()
	if err := e.observer().Once(ctx); err != nil {
		t.Fatal(err)
	}
}

func (e *env) observations(state string) float64 {
	return testutil.ToFloat64(e.metrics.RunObservations.WithLabelValues(state))
}

// ended is the runs ended in phase, of the implementation family.
func (e *env) ended(phase string) float64 {
	return testutil.ToFloat64(e.metrics.RunsEnded.WithLabelValues(string(run.TaskImplement), phase))
}

// TestRunLifecycleFromKelos follows a run from its queued submission to
// its Task's cleanup, after which the ledger frees its name for the
// owner's next request.
func TestRunLifecycleFromKelos(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	e.observe(t) // queued, no Task yet: left alone
	if st, exists := e.run(t, name); st != "submitting" || exists {
		t.Fatalf("queued run %s exists %v, want submitting", st, exists)
	}
	e.perform(t)
	e.kelos.SetPhase(name, kelos.PhaseRunning)
	e.observe(t)
	var phase string
	storetest.QueryRow(t, e.dbURL, `SELECT phase FROM runs WHERE name = $1`, []any{name}, &phase)
	if st, exists := e.run(t, name); st != "active" || !exists || phase != kelos.PhaseRunning || e.observations(ObservedActive) != 1 {
		t.Fatalf("running Task: run %s exists %v phase %s", st, exists, phase)
	}
	e.observe(t) // unchanged: nothing recorded
	if e.observations(ObservedActive) != 1 {
		t.Fatal("an unchanged run was recorded again")
	}
	e.kelos.SetPhase(name, kelos.PhaseSucceeded)
	e.observe(t)
	if st, exists := e.run(t, name); st != "finished" || !exists || e.observations(ObservedFinished) != 1 {
		t.Fatalf("succeeded Task: run %s exists %v", st, exists)
	}
	if rec, _ := e.store.Ledger(ctx).Run(name); rec.Active || !rec.Exists {
		t.Fatalf("ledger %+v: a finished run whose Task exists is still a duplicate", rec)
	}
	e.kelos.Delete(name) // Kelos's TTL cleanup
	e.observe(t)
	if st, exists := e.run(t, name); st != "finished" || exists || e.observations(ObservedGone) != 1 {
		t.Fatalf("cleaned-up Task: run %s exists %v", st, exists)
	}
	if n := e.ended(kelos.PhaseSucceeded); n != 1 || e.ended(metrics.RunGone) != 0 {
		t.Fatalf("runs ended Succeeded %v, gone %v: want the end counted once, the cleanup not", n,
			e.ended(metrics.RunGone))
	}
	if rec, _ := e.store.Ledger(ctx).Run(name); rec.Active || rec.Exists {
		t.Fatalf("ledger %+v: the name is not free for a new request", rec)
	}
}

func TestDeletedTaskOfAnActiveRunIsGone(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	e.kelos.Delete(name) // the owner cancelled it
	e.observe(t)
	if st, exists := e.run(t, name); st != "finished" || exists {
		t.Fatalf("deleted Task: run %s exists %v, want finished and gone", st, exists)
	}
	if n := e.ended(metrics.RunGone); n != 1 || e.ended(kelos.PhaseSucceeded) != 0 {
		t.Fatalf("runs ended gone %v: want the deleted active run counted gone", n)
	}
}

type failingList struct{ TaskAPI }

func (failingList) List(context.Context, string) ([]kelos.Task, error) {
	return nil, errors.New("kelos unavailable")
}

func TestObserverListFailureChangesNothing(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	o := e.observer()
	o.Kelos = failingList{e.api}
	if err := o.Once(ctx); err == nil {
		t.Fatal("a failed list was not reported")
	}
	if st, exists := e.run(t, name); st != "active" || !exists {
		t.Fatalf("run %s exists %v after a failed list, want unchanged", st, exists)
	}
}

func TestObserverWithNoRunsListsNothing(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	o := e.observer()
	o.Kelos = failingList{e.api}
	if err := o.Once(ctx); err != nil {
		t.Fatalf("Once without runs = %v, want no list at all", err)
	}
}

// failingObserve fails ObserveRun while fail is set.
type failingObserve struct {
	ObserverStore
	fail bool
}

func (f *failingObserve) ObserveRun(ctx context.Context, name string, inboxID int64, exists bool, phase string) (bool, error) {
	if f.fail {
		return false, errors.New("db down")
	}
	return f.ObserverStore.ObserveRun(ctx, name, inboxID, exists, phase)
}

// endedCount counts the runs it is told ended, failing with err.
type endedCount struct {
	names []string
	err   error
}

func (c *endedCount) Finished(_ context.Context, r store.ObservedRun, _ kelos.Task) error {
	c.names = append(c.names, r.Name)
	return c.err
}

// TestEndedHooksToldOnceAfterTheRecord: an Ended hook is told of a
// finished run only once its observation is recorded, so a failed record
// retried tells it once, and its failure is logged without failing the
// observation.
func TestEndedHooksToldOnceAfterTheRecord(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	e.kelos.SetPhase(name, kelos.PhaseSucceeded)
	hook := &endedCount{err: errors.New("github down")}
	st := &failingObserve{ObserverStore: e.store, fail: true}
	o := e.observer()
	o.Store, o.Ended = st, []FinishHook{hook}
	if err := o.Once(ctx); err == nil || len(hook.names) != 0 {
		t.Fatalf("failed record: Once = %v, ended told %v; want the error and no hook", err, hook.names)
	}
	st.fail = false
	for range 2 {
		if err := o.Once(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(hook.names) != 1 || hook.names[0] != name {
		t.Fatalf("ended told %v, want %s once", hook.names, name)
	}
	if logs := e.logs.String(); !strings.Contains(logs, `"msg":"ended run not told"`) ||
		!strings.Contains(logs, `"error":"github down"`) {
		t.Errorf("logs %q, want the hook's failure", logs)
	}
}

// TestEndedHooksNotRetoldOnAFinishedRun: a run already recorded finished
// whose Task's phase changes is recorded again, but its Ended hooks are
// not told a second time, nor its end counted again.
func TestEndedHooksNotRetoldOnAFinishedRun(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	e.kelos.SetPhase(name, kelos.PhaseSucceeded)
	hook := &endedCount{}
	o := e.observer()
	o.Ended = []FinishHook{hook}
	if err := o.Once(ctx); err != nil {
		t.Fatal(err)
	}
	e.kelos.SetPhase(name, kelos.PhaseFailed)
	if err := o.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.observations(ObservedFinished); got != 2 {
		t.Fatalf("finished observations %v, want 2: the changed phase recorded again", got)
	}
	if len(hook.names) != 1 || hook.names[0] != name {
		t.Fatalf("ended told %v, want %s once", hook.names, name)
	}
	if s, f := e.ended(kelos.PhaseSucceeded), e.ended(kelos.PhaseFailed); s != 1 || f != 0 {
		t.Fatalf("runs ended succeeded %v failed %v, want 1 and 0: one end, under its first phase", s, f)
	}
}

// staleRuns is a replica's read of the runs taken before another
// replica recorded their end: every worker replica observes every run.
type staleRuns struct {
	ObserverStore
	runs []store.ObservedRun
}

func (s staleRuns) ObservedRuns(context.Context, int) ([]store.ObservedRun, error) {
	return s.runs, nil
}

// freedCount counts the runs it is told freed.
type freedCount struct{ names []string }

func (f *freedCount) Freed(_ context.Context, r store.ObservedRun) error {
	f.names = append(f.names, r.Name)
	return nil
}

// TestSecondReplicaDoesNotRetellAnEnd: two replicas that both read a run
// unfinished and see its Task end tell its Ended and Freed hooks, and
// count its end, once between them: the one that records the end first.
func TestSecondReplicaDoesNotRetellAnEnd(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	e.kelos.SetPhase(name, kelos.PhaseSucceeded)
	snapshot, err := e.store.ObservedRuns(ctx, DefaultObserveBatch)
	if err != nil || len(snapshot) != 1 || snapshot[0].State == store.RunFinished {
		t.Fatalf("snapshot %+v, %v; want the unfinished run", snapshot, err)
	}
	ended, freed := &endedCount{}, &freedCount{}
	first, second := e.observer(), e.observer()
	second.Store = staleRuns{ObserverStore: e.store, runs: snapshot}
	for _, o := range []*Observer{first, second} {
		o.Ended, o.Freed = []FinishHook{ended}, freed
		if err := o.Once(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(ended.names) != 1 || len(freed.names) != 1 || ended.names[0] != name || freed.names[0] != name {
		t.Fatalf("ended told %v, freed told %v; want %s once each", ended.names, freed.names, name)
	}
	if n := e.ended(kelos.PhaseSucceeded); n != 1 {
		t.Fatalf("runs ended %v, want 1", n)
	}
}
