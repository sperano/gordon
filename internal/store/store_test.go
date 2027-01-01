package store_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const (
	testTTL   = time.Minute
	noDelay   = time.Duration(0)
	longDelay = time.Hour
)

var ctx = context.Background()

func delivery(key string) store.Delivery {
	return store.Delivery{
		Source: event.SourceGitHub, DeliveryKey: key, RequestKey: "vikunja/comment/1",
		Kind: event.GitHubIssueComment, Scope: "github/sperano/gordon",
		Headers: map[string]string{"X-Test": "1"}, Body: []byte(`{"k":"` + key + `"}`),
	}
}

func accept(t *testing.T, s *store.Store, key string) int64 {
	t.Helper()
	id, dup, err := s.Accept(ctx, delivery(key))
	if err != nil || dup {
		t.Fatalf("Accept(%s) = %d, %v, %v; want new row", key, id, dup, err)
	}
	return id
}

// acceptRequest stores a delivery of another owner request than
// delivery()'s, so two deliveries of one run do not share a request.
func acceptRequest(t *testing.T, s *store.Store, key, requestKey string) int64 {
	t.Helper()
	d := delivery(key)
	d.RequestKey = requestKey
	id, dup, err := s.Accept(ctx, d)
	if err != nil || dup {
		t.Fatalf("Accept(%s) = %d, %v, %v; want new row", key, id, dup, err)
	}
	return id
}

func claimOne(t *testing.T, s *store.Store, owner string) store.Item {
	t.Helper()
	items, err := s.Claim(ctx, owner, 1, testTTL)
	if err != nil || len(items) != 1 {
		t.Fatalf("Claim = %d items, %v; want 1", len(items), err)
	}
	return items[0]
}

func TestMigrateIsIdempotentAndConcurrent(t *testing.T) {
	dbURL := storetest.Database(t)
	const migrators = 4
	applied := make([]int, migrators)
	errs := make([]error, migrators)
	var wg sync.WaitGroup
	for i := range migrators {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := store.Open(ctx, dbURL)
			if err != nil {
				errs[i] = err
				return
			}
			defer s.Close()
			applied[i], errs[i] = s.Migrate(ctx)
		}()
	}
	wg.Wait()
	total := 0
	for i := range migrators {
		if errs[i] != nil {
			t.Fatalf("migrator %d: %v", i, errs[i])
		}
		total += applied[i]
	}
	latest := store.LatestVersions()
	if total != latest.V1+latest.V2 {
		t.Fatalf("migrations applied %d times in all, want each once (%d)", total, latest.V1+latest.V2)
	}
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if n, err := s.Migrate(ctx); n != 0 || err != nil {
		t.Fatalf("re-run Migrate = %d, %v; want 0, nil", n, err)
	}
	if v, err := s.SchemaVersions(ctx); v != latest || err != nil {
		t.Fatalf("SchemaVersions = %+v, %v; want %+v", v, err, latest)
	}
}

// TestMigrateDropsShadowTasks: the shadow comparison's table is gone
// once the schema is current.
func TestMigrateDropsShadowTasks(t *testing.T) {
	_, dbURL := storetest.Open(t)
	var exists bool
	storetest.QueryRow(t, dbURL, `SELECT to_regclass('shadow_tasks') IS NOT NULL`, nil, &exists)
	if exists {
		t.Fatal("shadow_tasks still exists after the migrations")
	}
}

// costNoticesVersion is the last schema version with cost_notices.
const costNoticesVersion = 7

// TestMigrateRetiresCostNotices: the cost notices' table is dropped and
// every unfinished publish-cost action finished as cancelled, so none
// waits for ever for an executor; finished ones and other kinds keep
// their state.
func TestMigrateRetiresCostNotices(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateTo(ctx, costNoticesVersion); err != nil {
		t.Fatal(err)
	}
	id := accept(t, s, "cost")
	storetest.Exec(t, dbURL, `INSERT INTO cost_notices (name, inbox_id, family, task_id, phase, finished_at)
		VALUES ('run', $1, 'task-implement', 5, 'Succeeded', now())`, id)
	for key, kind := range map[string]string{"pending": "publish-cost", "running": "publish-cost",
		"ambiguous": "publish-cost", "failed": "publish-cost", "done": "publish-cost", "other": "post-notice"} {
		state := key
		if key == "other" {
			state = "pending"
		}
		storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, family, state, last_error,
			lease_token, lease_owner, lease_until)
			VALUES ($1, $2, $3, 'vikunja/task/5', 'vikunja-cost', $4, 'before',
				CASE WHEN $4 = 'running' THEN gen_random_uuid() END, CASE WHEN $4 = 'running' THEN 'w' END,
				CASE WHEN $4 = 'running' THEN now() END)`, id, key, kind, state)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var exists bool
	storetest.QueryRow(t, dbURL, `SELECT to_regclass('cost_notices') IS NOT NULL`, nil, &exists)
	if exists {
		t.Fatal("cost_notices still exists after the migrations")
	}
	want := map[string]string{
		"pending":   "done|cancelled: completion cost notices retired|true|true",
		"running":   "done|cancelled: completion cost notices retired|true|true",
		"ambiguous": "done|cancelled: completion cost notices retired|true|true",
		"failed":    "failed|before|false|true",
		"done":      "done|before|false|true",
		"other":     "pending|before|false|true",
	}
	for key, w := range want {
		var got string
		storetest.QueryRow(t, dbURL, `SELECT state || '|' || last_error || '|' || (finished_at IS NOT NULL)::text
			|| '|' || (lease_token IS NULL AND lease_owner IS NULL AND lease_until IS NULL)::text
			FROM actions WHERE key = $1`, []any{key}, &got)
		if got != w {
			t.Errorf("action %s = %q, want %q", key, got, w)
		}
	}
}

func TestSchemaVersionUnmigrated(t *testing.T) {
	s, err := store.Open(ctx, storetest.Database(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, err := s.SchemaVersions(ctx); !errors.Is(err, store.ErrUnmigrated) || !strings.HasPrefix(err.Error(), "schema v1: ") {
		t.Fatalf("SchemaVersions on an unmigrated database = %+v, %v; want a schema v1 ErrUnmigrated", v, err)
	}
}

// TestSchemaVersionsReadFailureIsNotUnmigrated: a failure other than a
// missing version table (here a cancelled context) is not reported as an
// unmigrated schema.
func TestSchemaVersionsReadFailureIsNotUnmigrated(t *testing.T) {
	s, err := store.Open(ctx, storetest.Database(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if v, err := s.SchemaVersions(cancelled); !errors.Is(err, context.Canceled) || errors.Is(err, store.ErrUnmigrated) {
		t.Fatalf("SchemaVersions with a cancelled context = %+v, %v; want context.Canceled, not ErrUnmigrated", v, err)
	}
}

// TestMigrateOpensTheV2Track: a database a v1-only release migrated has
// no v2 version table, so its versions read as unmigrated until Migrate
// applies exactly the v2 track, after the v1 rows it leaves alone.
func TestMigrateOpensTheV2Track(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	latest := store.LatestVersions()
	if err := s.MigrateTo(ctx, latest.V1); err != nil {
		t.Fatal(err)
	}
	if v, err := s.SchemaVersions(ctx); !errors.Is(err, store.ErrUnmigrated) || !strings.HasPrefix(err.Error(), "schema v2: ") {
		t.Fatalf("SchemaVersions without the v2 track = %+v, %v; want a schema v2 ErrUnmigrated", v, err)
	}
	if n, err := s.Migrate(ctx); n != latest.V2 || err != nil {
		t.Fatalf("Migrate = %d, %v; want the %d v2 migrations only", n, err, latest.V2)
	}
	if v, err := s.SchemaVersions(ctx); v != latest || err != nil {
		t.Fatalf("SchemaVersions = %+v, %v; want %+v", v, err, latest)
	}
	var comment string
	storetest.QueryRow(t, dbURL, `SELECT coalesce(obj_description('schema_migrations_v2'::regclass, 'pg_class'), '')`,
		nil, &comment)
	if want := "Applied migrations of the /v2/ API track (internal/store/migrations_v2)."; comment != want {
		t.Fatalf("schema_migrations_v2 comment = %q, want %q", comment, want)
	}
}

// TestMigrateLeavesAV2TrackAheadAlone: a v2 track a newer release
// advanced is neither rolled back nor re-applied.
func TestMigrateLeavesAV2TrackAheadAlone(t *testing.T) {
	s, dbURL := storetest.Open(t)
	latest := store.LatestVersions()
	storetest.Exec(t, dbURL, `INSERT INTO schema_migrations_v2 (version) VALUES ($1)`, latest.V2+1)
	if n, err := s.Migrate(ctx); n != 0 || err != nil {
		t.Fatalf("Migrate = %d, %v; want 0, nil", n, err)
	}
	want := store.Versions{V1: latest.V1, V2: latest.V2 + 1}
	if v, err := s.SchemaVersions(ctx); v != want || err != nil {
		t.Fatalf("SchemaVersions = %+v, %v; want %+v", v, err, want)
	}
}

func TestAcceptDeduplicatesDeliveryKey(t *testing.T) {
	s, _ := storetest.Open(t)
	first := accept(t, s, "k1")
	if id, dup, err := s.Accept(ctx, delivery("k1")); !dup || id != 0 || err != nil {
		t.Fatalf("second Accept(k1) = %d, %v, %v; want 0, true, nil", id, dup, err)
	}
	second := accept(t, s, "k2")
	if second == first {
		t.Fatalf("distinct delivery keys share row %d", first)
	}
	it := claimOne(t, s, "w")
	want := delivery("k1")
	if it.ID != first || it.DeliveryKey != "k1" || it.RequestKey != want.RequestKey || it.Kind != want.Kind ||
		it.Scope != want.Scope || it.Source != want.Source || string(it.Body) != string(want.Body) ||
		it.Headers["X-Test"] != "1" || it.Attempts != 1 {
		t.Fatalf("claimed %+v, want the stored k1 delivery on its first attempt", it)
	}
}

// TestOpenTurnsJITOff: the store's sessions run without just-in-time
// compilation, which cost the board's read about a second of compiling.
func TestOpenTurnsJITOff(t *testing.T) {
	s, _ := storetest.Open(t)
	if v, err := s.Setting(ctx, "jit"); v != "off" || err != nil {
		t.Fatalf("jit = %q, %v; want off", v, err)
	}
}

// TestOpenKeepsTheURLsJIT: a jit parameter in the URL wins over Open's
// default.
func TestOpenKeepsTheURLsJIT(t *testing.T) {
	_, dbURL := storetest.Open(t)
	u, err := url.Parse(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("jit", "on")
	u.RawQuery = q.Encode()
	s, err := store.Open(ctx, u.String())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	if v, err := s.Setting(ctx, "jit"); v != "on" || err != nil {
		t.Fatalf("jit = %q, %v; want on", v, err)
	}
}

func TestOpenRefusesBadURLWithoutEchoingIt(t *testing.T) {
	_, err := store.Open(ctx, "postgres://u:s3cret@host:notaport/db")
	if err == nil || err.Error() != "database url invalid" {
		t.Fatalf("Open = %v, want the fixed refusal without the URL", err)
	}
}

func TestConnectRefusesBadURLWithoutEchoingIt(t *testing.T) {
	_, err := store.Connect(ctx, "postgres://u:s3cret@host:notaport/db")
	if err == nil || err.Error() != "database url invalid" {
		t.Fatalf("Connect = %v, want the fixed refusal without the URL", err)
	}
}

// unreachableDB is a URL nothing answers on: port 1 of the loopback.
const unreachableDB = "postgres://u:p@127.0.0.1:1/db?connect_timeout=1"

func TestConnectNeedsNoDatabaseUntilARead(t *testing.T) {
	s, err := store.Connect(ctx, unreachableDB)
	if err != nil {
		t.Fatalf("Connect = %v, want a store", err)
	}
	defer s.Close()
	if err := s.Ping(ctx); err == nil {
		t.Fatal("Ping succeeded with no database, want the connection error")
	}
	if _, err := store.Open(ctx, unreachableDB); err == nil || !strings.HasPrefix(err.Error(), "ping: ") {
		t.Fatalf("Open = %v, want the ping error", err)
	}
}

func TestClaimLeaseContention(t *testing.T) {
	s, _ := storetest.Open(t)
	const rows, workers = 40, 4
	for i := range rows {
		accept(t, s, fmt.Sprintf("k%02d", i))
	}
	claimed := make([][]int64, workers)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				items, err := s.Claim(ctx, fmt.Sprintf("w%d", w), 3, testTTL)
				if err != nil {
					t.Errorf("worker %d: %v", w, err)
					return
				}
				if len(items) == 0 {
					return
				}
				for _, it := range items {
					claimed[w] = append(claimed[w], it.ID)
				}
			}
		}()
	}
	wg.Wait()
	var all []int64
	for _, ids := range claimed {
		all = append(all, ids...)
	}
	slices.Sort(all)
	if len(all) != rows || len(slices.Compact(slices.Clone(all))) != rows {
		t.Fatalf("claimed %d rows (%d distinct), want each of %d exactly once", len(all), len(slices.Compact(all)), rows)
	}
}

func TestLeasedRowIsNotClaimedAgainUntilExpiry(t *testing.T) {
	s, dbURL := storetest.Open(t)
	accept(t, s, "k")
	first := claimOne(t, s, "a")
	if items, err := s.Claim(ctx, "b", 1, testTTL); len(items) != 0 || err != nil {
		t.Fatalf("Claim under a live lease = %d items, %v; want none", len(items), err)
	}
	storetest.Exec(t, dbURL, `UPDATE inbox SET lease_until = now() - interval '1 second'`)
	second := claimOne(t, s, "b")
	if second.ID != first.ID || second.Token == first.Token || second.Attempts != 2 {
		t.Fatalf("reclaim = %+v, want row %d under a new token on attempt 2", second.Lease, first.ID)
	}
	if err := s.Retry(ctx, first.Lease, noDelay, "late"); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("Retry with the expired lease = %v, want ErrLeaseLost", err)
	}
	if err := s.Fail(ctx, first.Lease, "late"); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("Fail with the expired lease = %v, want ErrLeaseLost", err)
	}
}

func TestRetryDeferAndFail(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := accept(t, s, "k")
	it := claimOne(t, s, "w")
	if err := s.Retry(ctx, it.Lease, longDelay, "github unavailable"); err != nil {
		t.Fatal(err)
	}
	if items, _ := s.Claim(ctx, "w", 1, testTTL); len(items) != 0 {
		t.Fatal("row claimed before its backoff elapsed")
	}
	var lastErr string
	var attempts int
	storetest.QueryRow(t, dbURL, `SELECT last_error, attempts FROM inbox WHERE id = $1`, []any{id}, &lastErr, &attempts)
	if lastErr != "github unavailable" || attempts != 1 {
		t.Fatalf("after Retry: last_error %q attempts %d, want the reason and 1", lastErr, attempts)
	}
	storetest.Exec(t, dbURL, `UPDATE inbox SET next_attempt_at = now()`)
	it = claimOne(t, s, "w")
	if err := s.Defer(ctx, it.Lease, noDelay); err != nil {
		t.Fatal(err)
	}
	it = claimOne(t, s, "w")
	if it.Attempts != 2 {
		t.Fatalf("attempts after a deferral = %d, want 2 (the deferred claim does not count)", it.Attempts)
	}
	if err := s.Fail(ctx, it.Lease, "gave up"); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE inbox SET next_attempt_at = now()`)
	if items, _ := s.Claim(ctx, "w", 1, testTTL); len(items) != 0 {
		t.Fatal("dead-lettered row claimed again")
	}
}
