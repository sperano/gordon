package store_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

var rateBase = time.Date(2026, 12, 11, 14, 0, 0, 0, time.UTC)

func rateLimit(resource string, remaining int, read time.Time) store.GitHubRateLimit {
	return store.GitHubRateLimit{Resource: resource, Limit: 9300, Remaining: remaining, Used: 9300 - remaining,
		ResetsAt: rateBase.Add(time.Hour), ReadAt: read}
}

// TestGitHubRateLimitsKeepTheLatestReading: each resource keeps its
// newest reading, an older one (a slower replica's) is dropped, and the
// readings are read by resource.
func TestGitHubRateLimitsKeepTheLatestReading(t *testing.T) {
	s, _ := storetest.Open(t)
	if got, err := s.GitHubRateLimits(ctx); err != nil || len(got) != 0 {
		t.Fatalf("GitHubRateLimits before a reading = %+v, %v; want none", got, err)
	}
	first := []store.GitHubRateLimit{rateLimit("graphql", 4000, rateBase), rateLimit("core", 9000, rateBase)}
	if err := s.RecordGitHubRateLimits(ctx, first); err != nil {
		t.Fatal(err)
	}
	newer := rateLimit("core", 8000, rateBase.Add(5*time.Minute))
	older := rateLimit("graphql", 100, rateBase.Add(-time.Minute))
	if err := s.RecordGitHubRateLimits(ctx, []store.GitHubRateLimit{newer, older}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GitHubRateLimits(ctx)
	want := []store.GitHubRateLimit{newer, first[0]}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("GitHubRateLimits = %+v, %v; want %+v", got, err, want)
	}
}

// TestGrantGitHubRateLimits: the worker records the readings, the web
// role reads them and may not write them.
func TestGrantGitHubRateLimits(t *testing.T) {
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
	for _, read := range []time.Time{rateBase, rateBase.Add(time.Minute)} {
		if err := ws.RecordGitHubRateLimits(ctx, []store.GitHubRateLimit{rateLimit("core", 9000, read)}); err != nil {
			t.Fatalf("worker RecordGitHubRateLimits: %v", err)
		}
	}
	webStore, err := store.Open(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer webStore.Close()
	got, err := webStore.GitHubRateLimits(ctx)
	if err != nil || len(got) != 1 || !got[0].ReadAt.Equal(rateBase.Add(time.Minute)) {
		t.Fatalf("web GitHubRateLimits = %+v, %v; want the worker's latest reading", got, err)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, q := range []string{`UPDATE github_rate_limits SET remaining = 0`, `DELETE FROM github_rate_limits`,
		`INSERT INTO github_rate_limits VALUES ('search', 30, 30, 0, now(), now())`} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", q, err)
		}
	}
	wconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer wconn.Close(ctx)
	for _, q := range []string{`DELETE FROM github_rate_limits`, `UPDATE github_rate_limits SET resource = 'x'`} {
		if _, err := wconn.Exec(ctx, q); !denied(err) {
			t.Errorf("worker %s = %v, want permission denied", q, err)
		}
	}
}
