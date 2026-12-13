package app

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const testBuildCatalog = `{
  "tool": {"repository": "sperano/tool", "environment": "lab", "branches": ["main"],
    "platforms": ["linux/arm64"]}
}`

func TestImageBuildSchedulerOffWithoutCatalogue(t *testing.T) {
	if sched := imageBuildScheduler(config.Worker{}, nil); sched != nil {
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
	sched := imageBuildScheduler(cfg, s)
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
	if _, err := u.Checks(ctx, "sperano/app", "sha"); err != errBuildChecksUnwired {
		t.Errorf("Checks = %v", err)
	}
}
