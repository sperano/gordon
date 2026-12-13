package store_test

import (
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

var probeBase = time.Date(2026, 12, 13, 22, 0, 0, 0, time.UTC)

const (
	amd64Builder = "tcp://bk-amd64:1234"
	arm64Builder = "tcp://bk-arm64:1234"
)

func healthyProbe(platform, address string, at time.Time) store.BuilderProbe {
	return store.BuilderProbe{Platform: platform, Address: address, State: "healthy", Workers: 1, CheckedAt: at}
}

func refusedProbe(platform, address string, at time.Time) store.BuilderProbe {
	return store.BuilderProbe{Platform: platform, Address: address, State: "refused",
		Error: "x509: certificate signed by unknown authority", CheckedAt: at}
}

// since is p with its Since.
func since(p store.BuilderProbe, at time.Time) store.BuilderProbe {
	p.Since = at
	return p
}

func recordProbes(t *testing.T, s *store.Store, probes ...store.BuilderProbe) []store.BuilderProbeChange {
	t.Helper()
	changes, err := s.RecordBuilderProbes(ctx, probes)
	if err != nil {
		t.Fatal(err)
	}
	return changes
}

func assertProbes(t *testing.T, s *store.Store, want ...store.BuilderProbe) {
	t.Helper()
	got, err := s.BuilderProbes(ctx)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("BuilderProbes = %+v, %v; want %+v", got, err, want)
	}
}

// TestBuilderProbesFirstRound: every platform gets a row, since its
// probe, and each is a change from no state; the rows read by platform.
func TestBuilderProbesFirstRound(t *testing.T) {
	s, _ := storetest.Open(t)
	assertProbes(t, s)
	arm := refusedProbe("linux/arm64", arm64Builder, probeBase)
	amd := healthyProbe("linux/amd64", amd64Builder, probeBase)
	// A probe's own Since is ignored.
	arm.Since = probeBase.Add(-time.Hour)
	changes := recordProbes(t, s, arm, amd)
	want := []store.BuilderProbeChange{{Probe: since(amd, probeBase)}, {Probe: since(arm, probeBase)}}
	if !slices.Equal(changes, want) {
		t.Fatalf("changes %+v, want %+v", changes, want)
	}
	assertProbes(t, s, since(amd, probeBase), since(arm, probeBase))
}

// TestBuilderProbesKeepSinceWhileTheStateHolds: a probe in the same
// state replaces the row but keeps its since and is no change; a flip
// starts since at the probe and returns the previous state.
func TestBuilderProbesKeepSinceWhileTheStateHolds(t *testing.T) {
	s, _ := storetest.Open(t)
	recordProbes(t, s, healthyProbe("linux/amd64", amd64Builder, probeBase),
		healthyProbe("linux/arm64", arm64Builder, probeBase))
	t1 := probeBase.Add(time.Minute)
	amd := healthyProbe("linux/amd64", amd64Builder, t1)
	amd.Workers = 3
	arm := refusedProbe("linux/arm64", arm64Builder, t1)
	changes := recordProbes(t, s, amd, arm)
	want := []store.BuilderProbeChange{{Previous: "healthy", Probe: since(arm, t1)}}
	if !slices.Equal(changes, want) {
		t.Fatalf("changes %+v, want %+v", changes, want)
	}
	assertProbes(t, s, since(amd, probeBase), since(arm, t1))
}

// TestBuilderProbesDropAnOlderProbe: a probe older than its row (a slower
// replica's round) changes nothing, and its platform's row stays.
func TestBuilderProbesDropAnOlderProbe(t *testing.T) {
	s, _ := storetest.Open(t)
	amd := healthyProbe("linux/amd64", amd64Builder, probeBase)
	recordProbes(t, s, amd)
	if changes := recordProbes(t, s, refusedProbe("linux/amd64", amd64Builder, probeBase.Add(-time.Second))); len(changes) != 0 {
		t.Fatalf("changes %+v from an older probe, want none", changes)
	}
	assertProbes(t, s, since(amd, probeBase))
}

// TestBuilderProbesDeleteUnprobedPlatforms: a round deletes the rows of
// the platforms it did not probe; no probes clears the table.
func TestBuilderProbesDeleteUnprobedPlatforms(t *testing.T) {
	s, _ := storetest.Open(t)
	recordProbes(t, s, healthyProbe("linux/amd64", amd64Builder, probeBase),
		healthyProbe("linux/arm64", arm64Builder, probeBase))
	arm := healthyProbe("linux/arm64", arm64Builder, probeBase.Add(time.Minute))
	recordProbes(t, s, arm)
	assertProbes(t, s, since(arm, probeBase))
	recordProbes(t, s)
	assertProbes(t, s)
}

// TestBuilderProbesRefuseAHealthyProbeWithAnError: the table's checks
// keep the vocabulary closed.
func TestBuilderProbesRefuseAHealthyProbeWithAnError(t *testing.T) {
	s, _ := storetest.Open(t)
	bad := healthyProbe("linux/amd64", amd64Builder, probeBase)
	bad.Error = "boom"
	if _, err := s.RecordBuilderProbes(ctx, []store.BuilderProbe{bad}); err == nil {
		t.Fatal("a healthy probe with an error was recorded")
	}
	unknown := healthyProbe("linux/amd64", amd64Builder, probeBase)
	unknown.State = "sleepy"
	if _, err := s.RecordBuilderProbes(ctx, []store.BuilderProbe{unknown}); err == nil {
		t.Fatal("an unknown state was recorded")
	}
	assertProbes(t, s)
}

// TestGrantBuilderProbes: the worker records and deletes the probes, the
// web role reads them and may not write them.
func TestGrantBuilderProbes(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, web := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Web: web}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	amd := healthyProbe("linux/amd64", amd64Builder, probeBase)
	for _, round := range [][]store.BuilderProbe{{amd, healthyProbe("linux/arm64", arm64Builder, probeBase)}, {amd}} {
		if _, err := ws.RecordBuilderProbes(ctx, round); err != nil {
			t.Fatalf("worker RecordBuilderProbes: %v", err)
		}
	}
	webStore, err := store.Open(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer webStore.Close()
	assertProbes(t, webStore, since(amd, probeBase))
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, q := range []string{`UPDATE builder_probes SET workers = 0`, `DELETE FROM builder_probes`,
		`INSERT INTO builder_probes VALUES ('linux/arm64', 'tcp://x:1', 'healthy', 1, '', now(), now())`} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", q, err)
		}
	}
	wconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer wconn.Close(ctx)
	if _, err := wconn.Exec(ctx, `UPDATE builder_probes SET platform = 'x'`); !denied(err) {
		t.Errorf("worker UPDATE of platform = %v, want permission denied", err)
	}
}
