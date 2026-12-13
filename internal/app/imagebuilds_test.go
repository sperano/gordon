package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildintake"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

const testBuildCatalog = `{
  "tool": {"repository": "sperano/tool", "environment": "lab", "branches": ["main"],
    "platforms": ["linux/arm64"]}
}`

func TestImageBuildSchedulerOffWithoutCatalogue(t *testing.T) {
	if sched := imageBuildScheduler(config.Worker{}, nil, nil); sched != nil {
		t.Fatal("scheduler made without a catalogue")
	}
}

// TestImageBuildTickUnderTheWorkerLease: the worker's tick takes the
// lease as the worker's id, claims a due build with the configured
// catalogue, and, with no Task submission yet, puts it back to queued
// with the unwired reason.
func TestImageBuildTickUnderTheWorkerLease(t *testing.T) {
	s, dbURL := storetest.Open(t)
	cat, err := buildcatalog.Load([]byte(testBuildCatalog))
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Worker{ID: "worker-7", LeaseTTL: time.Hour,
		ImageBuilds: config.ImageBuilds{Catalog: cat, TickInterval: time.Second, MaxRunning: 1}}
	sched := imageBuildScheduler(cfg, s, nil)
	ctx := context.Background()
	if err := s.ImageBuilds().Insert(ctx, store.ImageBuild{ID: "m1", Image: "tool", Environment: "lab",
		Kind: store.BuildManual, Ref: "main", State: store.BuildQueued, RequestedBy: "eric",
		Source: store.BuildSourceAPI}); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	imageBuildTick(sched, slog.New(slog.NewTextHandler(&log, nil)))(ctx)
	var owner string
	storetest.QueryRow(t, dbURL, `SELECT owner FROM worker_leases WHERE name = $1`, []any{store.LeaseImageBuilds}, &owner)
	if owner != "worker-7" {
		t.Fatalf("lease owner %q, want worker-7", owner)
	}
	got, err := s.ImageBuilds().Get(ctx, "m1")
	if want := "start failed: " + errBuildTasksUnwired.Error(); err != nil || got.State != store.BuildQueued ||
		got.Reason != want {
		t.Fatalf("m1 = %s %q, %v; want queued %q", got.State, got.Reason, err, want)
	}
	if !strings.Contains(log.String(), `msg="image build tick failed" error="start m1: image build Tasks are not wired yet"`) {
		t.Fatalf("log = %q", log.String())
	}
}

func TestUnwiredBuildsRefuseEveryCall(t *testing.T) {
	ctx := context.Background()
	u := unwiredBuilds{}
	if _, err := u.Start(ctx, store.ImageBuild{}); err != errBuildTasksUnwired {
		t.Errorf("Start = %v", err)
	}
	if err := u.Stop(ctx, "t"); err != errBuildTasksUnwired {
		t.Errorf("Stop = %v", err)
	}
}

// checkRuns answers LatestCheckRuns with runs, or err.
type checkRuns struct {
	runs  []upstream.CheckRun
	err   error
	asked []string
}

func (c *checkRuns) LatestCheckRuns(_ context.Context, repo, sha string) ([]upstream.CheckRun, error) {
	c.asked = append(c.asked, repo+"@"+sha)
	return c.runs, c.err
}

func TestBuildChecksReadTheLatestRuns(t *testing.T) {
	ctx := context.Background()
	reader := &checkRuns{runs: []upstream.CheckRun{{Name: "test", Status: "completed", Conclusion: "success"},
		{Name: "lint", Status: "in_progress"}}}
	got, err := buildChecks{reader}.Checks(ctx, "sperano/app", "abc")
	want := []buildqueue.CheckRun{{Name: "test", Status: "completed", Conclusion: "success"},
		{Name: "lint", Status: "in_progress"}}
	if err != nil || !slices.Equal(got, want) || !slices.Equal(reader.asked, []string{"sperano/app@abc"}) {
		t.Fatalf("Checks = %+v, %v (asked %v); want %+v", got, err, reader.asked, want)
	}
	boom := errors.New("boom")
	if _, err := (buildChecks{&checkRuns{err: boom}}).Checks(ctx, "sperano/app", "abc"); err != boom {
		t.Fatalf("Checks error = %v, want boom", err)
	}
}

func TestWireImageBuildIntake(t *testing.T) {
	cat, err := buildcatalog.Load([]byte(testBuildCatalog))
	if err != nil {
		t.Fatal(err)
	}
	proc := &worker.Processor{}
	ex := map[action.Kind]worker.Executor{}
	wireImageBuildIntake(config.Worker{}, nil, proc, upstream.GitHub{}, ex)
	if proc.Router.Builds != nil || proc.State.Builds != nil || proc.State.Changes != nil || len(ex) != 0 {
		t.Fatalf("image builds off wired %+v, %v", proc.Router.Builds, ex)
	}
	cfg := config.Worker{ImageBuilds: config.ImageBuilds{Catalog: cat}}
	sched := buildqueue.New(nil, unwiredBuilds{}, buildChecks{}, cat, wallClock{})
	wireImageBuildIntake(cfg, sched, proc, upstream.GitHub{}, ex)
	if proc.Router.Builds != cat || proc.State.Builds != cat || proc.State.Changes != (upstream.GitHub{}) {
		t.Fatalf("router catalogue %v, changes %v", proc.Router.Builds, proc.State.Changes)
	}
	if got, ok := ex[action.QueueImageBuild].(buildintake.Executor); !ok || got.Queue != sched {
		t.Fatalf("queue-image-build executor = %#v", ex[action.QueueImageBuild])
	}
}

// TestImageBuildReconcileLogsItsError: a reconcile that fails is logged,
// one that ends with its context is not.
func TestImageBuildReconcileLogsItsError(t *testing.T) {
	cat, err := buildcatalog.Load([]byte(`{"app": {"repository": "sperano/app", "environment": "prod",
		"branches": ["main"], "platforms": ["linux/amd64"], "onPush": {"branches": ["main"], "coalesce": true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	l := slog.New(slog.NewTextHandler(&log, nil))
	rec := &buildintake.Reconciler{Heads: failingHeads{}, Catalog: cat, Log: l}
	imageBuildReconcile(rec, l)(context.Background())
	if !strings.Contains(log.String(), `msg="reconciling the image branch heads failed" error="app main: no head"`) {
		t.Fatalf("log = %q", log.String())
	}
	log.Reset()
	done, cancel := context.WithCancel(context.Background())
	cancel()
	imageBuildReconcile(rec, l)(done)
	if log.Len() != 0 {
		t.Fatalf("log after the context ended = %q, want nothing", log.String())
	}
}

type failingHeads struct{}

func (failingHeads) BranchHead(context.Context, string, string) (string, error) {
	return "", errors.New("no head")
}
