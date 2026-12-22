package submit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/worker"
)

// claim claims the one due action as owner.
func (e *env) claim(t *testing.T, owner string) store.ClaimedAction {
	t.Helper()
	got, err := e.store.ClaimActions(ctx, owner, 1, testTTL)
	if err != nil || len(got) != 1 {
		t.Fatalf("ClaimActions(%s) = %d actions, %v; want 1", owner, len(got), err)
	}
	return got[0]
}

// expireLeases ends every action lease, as a worker that stopped
// renewing it would.
func (e *env) expireLeases(t *testing.T) {
	t.Helper()
	storetest.Exec(t, e.dbURL, `UPDATE actions SET lease_until = now() - interval '1 second' WHERE state = 'running'`)
}

// TestALostLeaseRecordsNothingAndCreatesOneTask: a worker whose lease
// on a submission expired and was taken over records no outcome (its
// write is refused by the lease token), and the two attempts create one
// Task between them, whichever of them sends first: the late one finds
// the run submitted, the recovering holder finds the Task its
// predecessor created.
func TestALostLeaseRecordsNothingAndCreatesOneTask(t *testing.T) {
	for _, c := range []struct {
		name       string
		staleFirst bool
		// recovered: the holder's recovery finds the stale worker's Task.
		recovered float64
	}{
		{"the holder sends first", false, 0},
		{"the stale worker sends first", true, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, dispatch.Limits{})
			name := e.implement(t, implementID, "claude-opus")
			stale := e.claim(t, "stale")
			e.expireLeases(t)
			holder := e.claim(t, "holder")
			if !holder.Recover || holder.ID != stale.ID {
				t.Fatalf("the takeover %+v, want the same action, recovered", holder)
			}
			if c.staleFirst {
				e.out.Perform(ctx, stale)
				if st, attempts, _ := e.action(t, name); st != store.ActionRunning || attempts != 2 {
					t.Fatalf("after the stale attempt: %s, %d attempts; want the holder's running claim", st, attempts)
				}
				e.out.Perform(ctx, holder)
			} else {
				e.out.Perform(ctx, holder)
				e.out.Perform(ctx, stale)
			}
			if n := len(e.kelos.Creates()); n != 1 {
				t.Fatalf("%d creates, want 1", n)
			}
			if st, attempts, _ := e.action(t, name); st != store.ActionDone || attempts != 2 {
				t.Fatalf("action %s after %d attempts, want done by the holder's", st, attempts)
			}
			recovered := e.out.Metrics.ActionResults.WithLabelValues("submit-task", worker.ResultRecovered)
			if got := testutil.ToFloat64(recovered); got != c.recovered {
				t.Fatalf("%v recovered attempts, want %v", got, c.recovered)
			}
			if !strings.Contains(e.logs.String(), `"action outcome not recorded"`) ||
				!strings.Contains(e.logs.String(), store.ErrLeaseLost.Error()) {
				t.Fatalf("the stale worker's refused write is not logged:\n%s", e.logs)
			}
			if st, exists := e.run(t, name); st == "submitting" || !exists {
				t.Fatalf("run %s (task exists %v), want submitted", st, exists)
			}
		})
	}
}

// failingRuns is the store whose RunToSubmit fails with err.
type failingRuns struct {
	Runs
	err error
}

func (f failingRuns) RunToSubmit(context.Context, string) (store.SubmitRun, error) {
	return store.SubmitRun{}, f.err
}

// TestARunReadFailureIsRetriedAndRecoversNothing: a store error reading
// the run is neither permanent nor a recovered submission.
func TestARunReadFailureIsRetriedAndRecoversNothing(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	down := errors.New("database away")
	ex := *e.exec
	ex.Runs = failingRuns{Runs: e.store, err: down}
	a := e.claim(t, "w").Action
	if err := ex.Execute(ctx, a); !errors.Is(err, down) || outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want %v, retried", err, down)
	}
	if applied, err := ex.Recover(ctx, a); applied || !errors.Is(err, down) {
		t.Fatalf("Recover = %v, %v; want not applied, %v", applied, err, down)
	}
	if n := len(e.kelos.Creates()); n != 0 {
		t.Fatalf("%d creates for %s, want none", n, name)
	}
}

// TestAnExistingTaskReadFailureIsRetried: a failed read of the Task
// (not a refusal) leaves recovery unknown and the submission retried,
// nothing created.
func TestAnExistingTaskReadFailureIsRetried(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	unavailable := &kelos.Error{Status: http.StatusServiceUnavailable}
	ex := *e.exec
	ex.Kelos = getFails{TaskAPI: e.api, name: name, err: unavailable}
	a := e.claim(t, "w").Action
	if applied, err := ex.Recover(ctx, a); applied || !errors.Is(err, unavailable) || outcome.IsPermanent(err) {
		t.Fatalf("Recover = %v, %v; want not applied, %v, retried", applied, err, unavailable)
	}
	if err := ex.Execute(ctx, a); !errors.Is(err, unavailable) || outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want %v, retried", err, unavailable)
	}
	if n := len(e.kelos.Creates()); n != 0 {
		t.Fatalf("%d creates, want none", n)
	}
}

// existsButGone is a Kelos API whose create answers AlreadyExists while
// its Get finds no Task: the name taken and freed between the two.
type existsButGone struct{ TaskAPI }

func (existsButGone) Create(context.Context, kelos.Task) (kelos.Task, error) {
	return kelos.Task{}, &kelos.Error{Status: http.StatusConflict, Reason: kelos.ReasonAlreadyExists, Sent: true}
}

func (existsButGone) Get(context.Context, string) (kelos.Task, json.RawMessage, error) {
	return kelos.Task{}, nil, &kelos.Error{Status: http.StatusNotFound}
}

// TestAnAlreadyExistsWithNoTaskIsRetried: a conflict whose Task is gone
// by the read is returned as is, to be retried, and records nothing.
func TestAnAlreadyExistsWithNoTaskIsRetried(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	ex := *e.exec
	ex.Kelos = existsButGone{e.api}
	err := ex.Execute(ctx, e.claim(t, "w").Action)
	if !kelos.IsAlreadyExists(err) || outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want the AlreadyExists, retried", err)
	}
	if st, exists := e.run(t, name); st != "submitting" || exists {
		t.Fatalf("run %s (task exists %v), want still submitting", st, exists)
	}
}

// TestAMalformedTaskSecretReferenceFailsTheSubmission: a built Task
// whose pod env cannot be read for its Secrets is never submitted.
func TestAMalformedTaskSecretReferenceFailsTheSubmission(t *testing.T) {
	e, s := tokenEnv(t)
	name := e.implement(t, implementID, "claude-opus")
	storetest.Exec(t, e.dbURL, `UPDATE runs SET task = jsonb_set(task, '{spec,worker,podOverrides,env}', '["x"]')
		WHERE name = $1`, name)
	e.perform(t)
	st, _, msg := e.action(t, name)
	if st != store.ActionFailed || !strings.HasPrefix(msg, "permanent: "+name+": ") || len(s.calls) != 0 ||
		len(e.kelos.Creates()) != 0 {
		t.Fatalf("state %s (%s), %d applies, %d creates; want failed with none", st, msg, len(s.calls),
			len(e.kelos.Creates()))
	}
}
