package app

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// stoppedContext is the worker's context once SIGTERM ended it.
func stoppedContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// TestReleaseImageBuildLeaseOnShutdown: once the worker's context ended,
// its image build lease is handed back, so another replica takes it at
// once instead of after GORDON_LEASE_TTL.
func TestReleaseImageBuildLeaseOnShutdown(t *testing.T) {
	s, _ := storetest.Open(t)
	cfg := buildTasksConfig(t)
	sched := imageBuildScheduler(cfg, s, nil, nil)
	ctx := context.Background()
	if _, held, err := s.AcquireWorkerLease(ctx, store.LeaseImageBuilds, cfg.ID, time.Hour); err != nil || !held {
		t.Fatalf("AcquireWorkerLease = %v, %v", held, err)
	}
	var log bytes.Buffer
	releaseImageBuildLease(stoppedContext(), sched, slog.New(slog.NewTextHandler(&log, nil)))
	if _, held, err := s.AcquireWorkerLease(ctx, store.LeaseImageBuilds, "worker-8", time.Hour); err != nil || !held {
		t.Fatalf("another replica's acquire after the release = %v, %v; want held", held, err)
	}
	if log.Len() != 0 {
		t.Errorf("log = %q, want nothing", log.String())
	}
}

// TestReleaseImageBuildLeaseLogsAFailure: a release the database refuses
// is logged; the lease then expires with its TTL.
func TestReleaseImageBuildLeaseLogsAFailure(t *testing.T) {
	s, _ := storetest.Open(t)
	sched := imageBuildScheduler(buildTasksConfig(t), s, nil, nil)
	s.Close()
	var log bytes.Buffer
	releaseImageBuildLease(stoppedContext(), sched, slog.New(slog.NewTextHandler(&log, nil)))
	if !strings.Contains(log.String(), `msg="image build lease not released; it expires with its TTL" error=`) {
		t.Fatalf("log = %q", log.String())
	}
}
