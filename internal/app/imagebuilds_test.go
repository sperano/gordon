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
	"github.com/sperano/gordon/internal/buildrun"
	"github.com/sperano/gordon/internal/buildtask"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

const testBuildCatalog = `{
  "tool": {"repository": "sperano/tool", "environment": "lab", "branches": ["main"],
    "platforms": ["linux/arm64"]},
  "ios": {"repository": "sperano/ios", "environment": "lab", "artifact": "testflight", "branches": ["main"]}
}`

func TestImageBuildSchedulerOffWithoutCatalogue(t *testing.T) {
	if sched := imageBuildScheduler(config.Worker{}, nil, nil, nil); sched != nil {
		t.Fatal("scheduler made without a catalogue")
	}
}

// TestImageBuildTickUnderTheWorkerLease: the worker's tick takes the
// lease as the worker's id, claims a due build with the configured
// catalogue, and, with no Task template or no Kelos API, puts it back to
// queued with the reason naming what is missing.
func TestImageBuildTickUnderTheWorkerLease(t *testing.T) {
	for name, tc := range map[string]struct {
		template bool
		missing  string
	}{
		"no template":        {false, "no task template"},
		"template, no Kelos": {true, "no Kelos API"},
	} {
		t.Run(name, func(t *testing.T) { tickUnwired(t, tc.template, tc.missing) })
	}
}

// tickUnwired runs one worker tick with no Kelos API, with or without a
// Task template, and checks the claimed build is refused for missing.
func tickUnwired(t *testing.T, template bool, missing string) {
	s, dbURL := storetest.Open(t)
	cfg := buildTasksConfig(t)
	if !template {
		cfg.ImageBuilds.Templates = buildtask.Templates{}
	}
	sched := imageBuildScheduler(cfg, s, nil, nil)
	ctx := context.Background()
	if err := s.ImageBuilds().Insert(ctx, store.ImageBuild{ID: "m1", Image: "tool", Environment: "lab",
		Kind: store.BuildManual, Ref: "main", State: store.BuildQueued, RequestedBy: "eric",
		Source: store.BuildSourceAPI}); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	imageBuildTick(sched, nil, slog.New(slog.NewTextHandler(&log, nil)))(ctx)
	var owner string
	storetest.QueryRow(t, dbURL, `SELECT owner FROM worker_leases WHERE name = $1`, []any{store.LeaseImageBuilds}, &owner)
	if owner != "worker-7" {
		t.Fatalf("lease owner %q, want worker-7", owner)
	}
	got, err := s.ImageBuilds().Get(ctx, "m1")
	if want := "start failed: image build Tasks are not wired: " + missing; err != nil || got.State != store.BuildQueued ||
		got.Reason != want {
		t.Fatalf("m1 = %s %q, %v; want queued %q", got.State, got.Reason, err, want)
	}
	if want := `msg="image build tick failed" error="start m1: image build Tasks are not wired: ` + missing + `"`; !strings.Contains(log.String(), want) {
		t.Fatalf("log = %q", log.String())
	}
}

func TestUnwiredBuildsRefuseEveryCall(t *testing.T) {
	ctx := context.Background()
	u := unwiredBuilds{err: errNoKelosAPI}
	if _, err := u.Start(ctx, store.ImageBuild{}); err != errNoKelosAPI {
		t.Errorf("Start = %v", err)
	}
	if err := u.Stop(ctx, store.ImageBuild{}, "t"); err != errNoKelosAPI {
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
	wireImageBuildIntake(config.Worker{}, nil, nil, proc, upstream.GitHub{}, ex)
	if proc.Router.Builds != nil || proc.State.Builds != nil || proc.State.Changes != nil ||
		proc.State.ImageBuilds != nil || len(ex) != 0 {
		t.Fatalf("image builds off wired %+v, %v", proc.Router.Builds, ex)
	}
	cfg := config.Worker{ImageBuilds: config.ImageBuilds{Catalog: cat}}
	sched := buildqueue.New(nil, unwiredBuilds{}, buildChecks{}, cat, wallClock{})
	reader := store.ImageBuilds{}
	wireImageBuildIntake(cfg, sched, reader, proc, upstream.GitHub{}, ex)
	if proc.Router.Builds != cat || proc.State.Builds != cat || proc.State.Changes != (upstream.GitHub{}) ||
		proc.State.ImageBuilds != reader {
		t.Fatalf("router catalogue %v, changes %v, builds %v", proc.Router.Builds, proc.State.Changes,
			proc.State.ImageBuilds)
	}
	if got, ok := ex[action.QueueImageBuild].(buildintake.Executor); !ok || got.Queue != sched {
		t.Fatalf("queue-image-build executor = %#v", ex[action.QueueImageBuild])
	}
	if got, ok := ex[action.CancelImageBuild].(buildintake.CancelExecutor); !ok || got.Queue != sched {
		t.Fatalf("cancel-image-build executor = %#v", ex[action.CancelImageBuild])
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

// TestUnwiredReasonNamesWhatIsMissing: the template first, then the
// Kelos API.
func TestUnwiredReasonNamesWhatIsMissing(t *testing.T) {
	withTemplate := config.Worker{ImageBuilds: config.ImageBuilds{
		Templates: buildtask.Templates{TestFlight: &buildtask.Template{}}}}
	for name, tc := range map[string]struct {
		cfg  config.Worker
		want string
	}{
		"no template":        {config.Worker{}, "image build Tasks are not wired: no task template"},
		"template, no Kelos": {withTemplate, "image build Tasks are not wired: no Kelos API"},
	} {
		if got := unwiredReason(tc.cfg).Error(); got != tc.want {
			t.Errorf("%s: unwiredReason = %q, want %q", name, got, tc.want)
		}
	}
}

// testTaskTemplate is a build Task template.
const testTaskTemplate = `{"apiVersion": "kelos.dev/v1alpha2", "kind": "Task",
  "spec": {"prompt": "request: {{.Request}}", "worker": {"type": "opencode",
    "podOverrides": {"activeDeadlineSeconds": 3600}}}}`

// buildTasksConfig is a worker configuration creating build Tasks.
func buildTasksConfig(t *testing.T) config.Worker {
	t.Helper()
	cat, err := buildcatalog.Load([]byte(testBuildCatalog))
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := buildtask.ParseTemplate([]byte(testTaskTemplate), route.KelosNamespace)
	if err != nil {
		t.Fatal(err)
	}
	return config.Worker{ID: "worker-7", LeaseTTL: time.Hour, Routing: profiletest.Defaults(), Kelos: &config.Kelos{},
		ImageBuilds: config.ImageBuilds{Catalog: cat, Templates: buildtask.Templates{Image: tmpl},
			TickInterval: time.Second, MaxRunning: 1}}
}

// TestBuildTasksNeedTheTemplateAndKelos: without either, no build Task
// writer, no observer and the unwired runner.
func TestBuildTasksNeedTheTemplateAndKelos(t *testing.T) {
	cfg := buildTasksConfig(t)
	k := &kelos.Client{}
	// Neither the writers nor the observer read it until they run.
	s := &store.Store{}
	noTemplate := cfg
	noTemplate.ImageBuilds.Templates = buildtask.Templates{}
	testFlightOnly := cfg
	testFlightOnly.ImageBuilds.Templates = buildtask.Templates{TestFlight: cfg.ImageBuilds.Templates.Image}
	noCatalog := cfg
	noCatalog.ImageBuilds.Catalog = nil
	for name, tc := range map[string]struct {
		cfg config.Worker
		k   *kelos.Client
		on  bool
	}{
		"on": {cfg, k, true}, "testflight template only": {testFlightOnly, k, true},
		"no template": {noTemplate, k, false}, "no Kelos": {cfg, nil, false},
		"no catalogue": {noCatalog, k, false},
	} {
		if got := buildTasksOn(tc.cfg, tc.k); got != tc.on {
			t.Errorf("%s: buildTasksOn = %v, want %v", name, got, tc.on)
		}
		ex := executors(tc.cfg, s, tc.k, nil, nil, discardLog(), nil, nil)
		_, create := ex[action.CreateBuildTask]
		_, del := ex[action.DeleteBuildTask]
		if create != tc.on || del != tc.on {
			t.Errorf("%s: build task executors %v %v, want %v", name, create, del, tc.on)
		}
		sched := imageBuildScheduler(tc.cfg, s, tc.k, nil)
		if obs := buildObserver(tc.cfg, s, tc.k, sched, discardLog()); (obs != nil) != tc.on {
			t.Errorf("%s: observer %v, want %v", name, obs != nil, tc.on)
		}
	}
	if ex := executors(cfg, s, k, nil, nil, discardLog(), nil, nil); ex[action.CreateBuildTask].(buildrun.Creator).Delay != time.Second {
		t.Error("the creation's delay is not the tick interval")
	}
}

// TestABuildRunsThroughTheOutbox: a tick claims a build and queues its
// Task's creation, the creation's executor creates the Task, and the
// next tick reports the Task's end.
func TestABuildRunsThroughTheOutbox(t *testing.T) {
	s, _ := storetest.Open(t)
	srv := kelostest.New(route.KelosNamespace)
	defer srv.Close()
	k := &kelos.Client{BaseURL: srv.URL, Namespace: route.KelosNamespace, HTTP: srv.Client()}
	cfg := buildTasksConfig(t)
	sched := imageBuildScheduler(cfg, s, k, nil)
	tick := imageBuildTick(sched, buildObserver(cfg, s, k, sched, discardLog()), discardLog())
	ctx := context.Background()
	if err := s.ImageBuilds().Insert(ctx, store.ImageBuild{ID: "m1", Image: "tool", Environment: "lab",
		Kind: store.BuildManual, Ref: "main", State: store.BuildQueued, RequestedBy: "eric",
		Source: store.BuildSourceAPI}); err != nil {
		t.Fatal(err)
	}
	tick(ctx)
	b, err := s.ImageBuilds().Get(ctx, "m1")
	name, _ := buildtask.TaskName(b)
	if err != nil || b.State != store.BuildRunning || b.TaskName != name {
		t.Fatalf("m1 = %s %q, %v; want running %s", b.State, b.TaskName, err, name)
	}
	claimed, err := s.ClaimActions(ctx, "w", 2, time.Minute)
	if err != nil || len(claimed) != 1 || claimed[0].Action.Kind != action.CreateBuildTask {
		t.Fatalf("ClaimActions = %+v, %v; want the creation", claimed, err)
	}
	ex := executors(cfg, s, k, nil, nil, discardLog(), nil, nil)
	if err := ex[action.CreateBuildTask].Execute(ctx, claimed[0].Action); err != nil {
		t.Fatal(err)
	}
	if err := s.ActionDone(ctx, claimed[0].Lease); err != nil {
		t.Fatal(err)
	}
	task, ok := srv.Task(name)
	if !ok || task.Metadata.Labels[buildtask.LabelBuild] != "m1" {
		t.Fatalf("Task %s = %+v, %v", name, task.Metadata, ok)
	}
	task.Status = &kelos.Status{Phase: kelos.PhaseSucceeded, Results: map[string]string{
		buildtask.ResultKey: `{"status":"succeeded","reason":"pinned"}`}}
	srv.Put(task)
	tick(ctx)
	if b, err = s.ImageBuilds().Get(ctx, "m1"); err != nil || b.State != store.BuildSucceeded || b.Reason != "pinned" {
		t.Fatalf("m1 = %s %q, %v; want succeeded pinned", b.State, b.Reason, err)
	}
}

// TestALostTaskFailsItsBuild: a running build whose created Task is
// gone fails as lost on the next tick.
func TestALostTaskFailsItsBuild(t *testing.T) {
	s, dbURL := storetest.Open(t)
	srv := kelostest.New(route.KelosNamespace)
	defer srv.Close()
	k := &kelos.Client{BaseURL: srv.URL, Namespace: route.KelosNamespace, HTTP: srv.Client()}
	cfg := buildTasksConfig(t)
	sched := imageBuildScheduler(cfg, s, k, nil)
	tick := imageBuildTick(sched, buildObserver(cfg, s, k, sched, discardLog()), discardLog())
	ctx := context.Background()
	if err := s.ImageBuilds().Insert(ctx, store.ImageBuild{ID: "m1", Image: "tool", Environment: "lab",
		Kind: store.BuildManual, Ref: "main", State: store.BuildQueued, RequestedBy: "eric",
		Source: store.BuildSourceAPI}); err != nil {
		t.Fatal(err)
	}
	tick(ctx)
	storetest.Exec(t, dbURL, `UPDATE actions SET state = 'done' WHERE kind = $1`, string(action.CreateBuildTask))
	tick(ctx)
	b, err := s.ImageBuilds().Get(ctx, "m1")
	if err != nil || b.State != store.BuildFailed || b.Reason != buildqueue.ReasonTaskLost {
		t.Fatalf("m1 = %s %q, %v; want failed, task lost", b.State, b.Reason, err)
	}
}

// TestImageBuildTickLogsAFailedObservation and still ticks.
func TestImageBuildTickLogsAFailedObservation(t *testing.T) {
	s, _ := storetest.Open(t)
	srv := kelostest.New(route.KelosNamespace)
	srv.Close()
	k := &kelos.Client{BaseURL: srv.URL, Namespace: route.KelosNamespace, HTTP: srv.Client()}
	cfg := buildTasksConfig(t)
	sched := imageBuildScheduler(cfg, s, k, nil)
	ctx := context.Background()
	if err := s.ImageBuilds().Insert(ctx, store.ImageBuild{ID: "m1", Image: "tool", Environment: "lab",
		Kind: store.BuildManual, Ref: "main", State: store.BuildRunning, RequestedBy: "eric",
		Source: store.BuildSourceAPI, TaskName: "img-tool-m1-00000000"}); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, nil))
	imageBuildTick(sched, buildObserver(cfg, s, k, sched, logger), logger)(ctx)
	if !strings.Contains(log.String(), `msg="image build observation failed" error="list build tasks: kelos list: `) {
		t.Fatalf("log = %q", log.String())
	}
}

// TestABuildWaitsForTheLiveTaskOfACancelledOne: the worker's scheduler
// reads the build Tasks from Kelos, so a build Task still running for a
// cancelled build holds its key until it ended.
func TestABuildWaitsForTheLiveTaskOfACancelledOne(t *testing.T) {
	s, _ := storetest.Open(t)
	srv := kelostest.New(route.KelosNamespace)
	defer srv.Close()
	k := &kelos.Client{BaseURL: srv.URL, Namespace: route.KelosNamespace, HTTP: srv.Client()}
	cfg := buildTasksConfig(t)
	sched := imageBuildScheduler(cfg, s, k, nil)
	tick := imageBuildTick(sched, buildObserver(cfg, s, k, sched, discardLog()), discardLog())
	ctx := context.Background()
	finished := time.Now()
	for _, b := range []store.ImageBuild{
		{ID: "m1", State: store.BuildCancelled, FinishedAt: &finished},
		{ID: "m2", State: store.BuildQueued},
	} {
		b.Image, b.Environment, b.Kind, b.Ref = "tool", "lab", store.BuildManual, "main"
		b.RequestedBy, b.Source, b.Attempt = "eric", store.BuildSourceAPI, 1
		if err := s.ImageBuilds().Insert(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	srv.Put(kelos.Task{Metadata: kelos.Metadata{Name: "img-tool-m1",
		Labels: buildtask.Owner{BuildID: "m1", Attempt: 1}.Labels()},
		Spec: kelos.Spec{Prompt: "p", Worker: &kelos.Worker{Type: "opencode"}}})
	srv.SetPhase("img-tool-m1", kelos.PhaseRunning)
	tick(ctx)
	if b, err := s.ImageBuilds().Get(ctx, "m2"); err != nil || b.State != store.BuildQueued {
		t.Fatalf("m2 = %s, %v; want queued behind m1's Task", b.State, err)
	}
	srv.SetPhase("img-tool-m1", kelos.PhaseSucceeded)
	tick(ctx)
	if b, err := s.ImageBuilds().Get(ctx, "m2"); err != nil || b.State != store.BuildRunning {
		t.Fatalf("m2 = %s, %v; want running once m1's Task ended", b.State, err)
	}
}
