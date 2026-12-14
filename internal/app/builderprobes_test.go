package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/builders/builderstest"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func TestBuilderProbeMonitorOffWithoutServers(t *testing.T) {
	if m := builderProbeMonitor(config.BuilderProbes{Interval: time.Minute}, nil, slog.New(slog.DiscardHandler)); m != nil {
		t.Fatal("monitor made without servers")
	}
}

// closedAddress is a tcp:// address nothing listens on.
func closedAddress(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return "tcp://" + addr
}

// TestBuilderProbeRoundRecordsInTheStore: the worker's monitor probes the
// configured builder with the configured certificate and records it.
func TestBuilderProbeRoundRecordsInTheStore(t *testing.T) {
	s, _ := storetest.Open(t)
	addr := closedAddress(t)
	cfg := config.BuilderProbes{Servers: map[string]string{"linux/arm64": addr},
		CertDir: builderstest.WriteClientCerts(t), Interval: time.Minute}
	var log bytes.Buffer
	builderProbeMonitor(cfg, s, slog.New(slog.NewTextHandler(&log, nil))).ProbeAll(context.Background())
	got, err := s.BuilderProbes(context.Background())
	if err != nil || len(got) != 1 {
		t.Fatalf("BuilderProbes = %+v, %v; want the arm64 builder", got, err)
	}
	if p := got[0]; p.Platform != "linux/arm64" || p.Address != addr || p.State != "unreachable" ||
		!strings.Contains(p.Error, "connection refused") || !p.Since.Equal(p.CheckedAt) {
		t.Fatalf("probe %+v, want arm64 unreachable on the connection refused", p)
	}
	if !strings.Contains(log.String(), `level=WARN msg="builder linux/arm64: unreachable: `) {
		t.Fatalf("log = %q", log.String())
	}
}

func TestClearBuilderProbes(t *testing.T) {
	s, _ := storetest.Open(t)
	ctx := context.Background()
	if _, err := s.RecordBuilderProbes(ctx, []store.BuilderProbe{{Platform: "linux/amd64", Address: "tcp://bk:1",
		State: "healthy", Workers: 1, CheckedAt: time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	clearBuilderProbes(ctx, s, slog.New(slog.NewTextHandler(&log, nil)))
	if got, err := s.BuilderProbes(ctx); err != nil || len(got) != 0 {
		t.Fatalf("BuilderProbes = %+v, %v after the clear; want none", got, err)
	}
	if log.Len() != 0 {
		t.Fatalf("log = %q, want nothing", log.String())
	}
}

// failingRecorder refuses every record.
type failingRecorder struct{}

func (failingRecorder) RecordBuilderProbes(context.Context, []store.BuilderProbe) ([]store.BuilderProbeChange, error) {
	return nil, errFailingRecorder
}

var errFailingRecorder = errors.New("connection reset")

func TestClearBuilderProbesLogsAFailure(t *testing.T) {
	var log bytes.Buffer
	clearBuilderProbes(context.Background(), failingRecorder{}, slog.New(slog.NewTextHandler(&log, nil)))
	if want := `level=WARN msg="clearing the builder probes failed" err="connection reset"`; !strings.Contains(log.String(), want) {
		t.Fatalf("log = %q, want %s", log.String(), want)
	}
}

// seedBuilderProbe records a healthy probe of platform.
func seedBuilderProbe(t *testing.T, s *store.Store, platform string) {
	t.Helper()
	if _, err := s.RecordBuilderProbes(context.Background(), []store.BuilderProbe{{Platform: platform,
		Address: "tcp://bk:1", State: "healthy", Workers: 1,
		CheckedAt: time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatal(err)
	}
}

// TestStartBuilderProbesOffClears: with the probes off, the worker clears
// the recorded probes once and runs no round.
func TestStartBuilderProbesOffClears(t *testing.T) {
	s, _ := storetest.Open(t)
	seedBuilderProbe(t, s, "linux/amd64")
	g := newGroup(context.Background())
	startBuilderProbesEvery(g, config.BuilderProbes{Interval: time.Minute}, s, slog.New(slog.DiscardHandler),
		func(context.Context, time.Duration, func(context.Context)) {
			t.Error("probe loop started with the probes off")
		})
	if err := g.Wait(); err != nil {
		t.Fatal(err)
	}
	if got, err := s.BuilderProbes(context.Background()); err != nil || len(got) != 0 {
		t.Fatalf("BuilderProbes = %+v, %v; want none", got, err)
	}
}

// TestStartBuilderProbesOnRunsTheMonitor: with the probes on, the worker
// runs the monitor's rounds at the configured interval instead of
// clearing.
func TestStartBuilderProbesOnRunsTheMonitor(t *testing.T) {
	const interval = 7 * time.Second
	s, _ := storetest.Open(t)
	seedBuilderProbe(t, s, "linux/amd64")
	addr := closedAddress(t)
	cfg := config.BuilderProbes{Servers: map[string]string{"linux/arm64": addr},
		CertDir: builderstest.WriteClientCerts(t), Interval: interval}
	var gotInterval time.Duration
	g := newGroup(context.Background())
	startBuilderProbesEvery(g, cfg, s, slog.New(slog.DiscardHandler),
		func(ctx context.Context, d time.Duration, fn func(context.Context)) {
			gotInterval = d
			fn(ctx)
		})
	if err := g.Wait(); err != nil {
		t.Fatal(err)
	}
	if gotInterval != interval {
		t.Fatalf("interval = %s, want %s", gotInterval, interval)
	}
	got, err := s.BuilderProbes(context.Background())
	if err != nil || len(got) != 1 || got[0].Platform != "linux/arm64" || got[0].State != "unreachable" {
		t.Fatalf("BuilderProbes = %+v, %v; want only arm64, unreachable", got, err)
	}
}
