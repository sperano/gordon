package app

import (
	"context"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildtask"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// testTestFlightTemplate is a TestFlight upload Task template, told
// apart from testTaskTemplate by its prompt.
const testTestFlightTemplate = `{"apiVersion": "kelos.dev/v1alpha2", "kind": "Task",
  "spec": {"prompt": "testflight {{.Image}} {{.Ref}}", "worker": {"type": "opencode",
    "podOverrides": {"activeDeadlineSeconds": 2400}}}}`

// testFlightConfig is buildTasksConfig with a TestFlight template too.
func testFlightConfig(t *testing.T) config.Worker {
	t.Helper()
	cfg := buildTasksConfig(t)
	tf, err := buildtask.ParseTemplate([]byte(testTestFlightTemplate), route.KelosNamespace)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ImageBuilds.Templates.TestFlight = tf
	return cfg
}

// manualRequest asks for a manual build of image's main.
func manualRequest(id, image string) buildqueue.Request {
	return buildqueue.Request{ID: id, Image: image, Environment: "lab", Kind: store.BuildManual, Ref: "main",
		RequestedBy: "eric", Source: store.BuildSourceAPI}
}

// TestATestFlightBuildRunsFromItsTemplate: the catalogue's testflight
// entry's build is stored as one, and its Task created from the
// TestFlight template.
func TestATestFlightBuildRunsFromItsTemplate(t *testing.T) {
	s, _ := storetest.Open(t)
	srv := kelostest.New(route.KelosNamespace)
	defer srv.Close()
	k := &kelos.Client{BaseURL: srv.URL, Namespace: route.KelosNamespace, HTTP: srv.Client()}
	cfg := testFlightConfig(t)
	sched := imageBuildScheduler(cfg, s, k, nil)
	ctx := context.Background()
	if _, _, err := sched.Submit(ctx, manualRequest("t1", "ios")); err != nil {
		t.Fatal(err)
	}
	imageBuildTick(sched, buildObserver(cfg, s, k, sched, discardLog()), discardLog())(ctx)
	b, err := s.ImageBuilds().Get(ctx, "t1")
	if err != nil || b.State != store.BuildRunning || b.Artifact != store.BuildArtifactTestFlight {
		t.Fatalf("t1 = %s %q, %v; want a running testflight build", b.State, b.Artifact, err)
	}
	claimed, err := s.ClaimActions(ctx, "w", 1, time.Minute)
	if err != nil || len(claimed) != 1 || claimed[0].Action.Kind != action.CreateBuildTask {
		t.Fatalf("ClaimActions = %+v, %v; want the creation", claimed, err)
	}
	ex := executors(cfg, s, k, nil, nil, discardLog(), nil, nil)
	if err := ex[action.CreateBuildTask].Execute(ctx, claimed[0].Action); err != nil {
		t.Fatal(err)
	}
	task, ok := srv.Task(b.TaskName)
	if !ok || task.Spec.Prompt != "testflight ios main" {
		t.Fatalf("Task %s = %q, %v; want the TestFlight prompt", b.TaskName, task.Spec.Prompt, ok)
	}
}

// TestATestFlightBuildWithoutItsTemplateStaysQueued: the worker has
// only the image template, so the upload's start is refused with the
// reason, and nothing is queued for it.
func TestATestFlightBuildWithoutItsTemplateStaysQueued(t *testing.T) {
	s, dbURL := storetest.Open(t)
	srv := kelostest.New(route.KelosNamespace)
	defer srv.Close()
	k := &kelos.Client{BaseURL: srv.URL, Namespace: route.KelosNamespace, HTTP: srv.Client()}
	cfg := buildTasksConfig(t)
	sched := imageBuildScheduler(cfg, s, k, nil)
	ctx := context.Background()
	if _, _, err := sched.Submit(ctx, manualRequest("t1", "ios")); err != nil {
		t.Fatal(err)
	}
	imageBuildTick(sched, nil, discardLog())(ctx)
	b, err := s.ImageBuilds().Get(ctx, "t1")
	if want := "start failed: no build task template for testflight builds"; err != nil ||
		b.State != store.BuildQueued || b.Reason != want {
		t.Fatalf("t1 = %s %q, %v; want queued %q", b.State, b.Reason, err, want)
	}
	var n int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM actions`, nil, &n)
	if n != 0 {
		t.Fatalf("%d actions queued, want none", n)
	}
}
