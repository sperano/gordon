package buildqueue_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildqueue/buildqueuetest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// t0 is the tests' start time, in whole seconds so that times read back
// from Postgres (microseconds) equal those written.
var t0 = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

// The timings of image "app" in testCatalog.
const (
	quiet       = 60 * time.Second
	maxWait     = 180 * time.Second
	maxAttempts = 2
)

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	shaC = "cccccccccccccccccccccccccccccccccccccccc"
)

// testCatalog: "app" pushes main and dev with two required checks and
// short timings, "plain" pushes main with the defaults and no checks,
// "tool" and "extra" are built on request only.
const testCatalog = `{
  "app": {"repository": "sperano/app", "environment": "prod", "branches": ["main", "dev"],
    "platforms": ["linux/amd64"],
    "onPush": {"branches": ["main", "dev"], "requiredChecks": ["test", "lint"],
      "quietSeconds": 60, "maxWaitSeconds": 180, "maxAttempts": 2}},
  "plain": {"repository": "sperano/plain", "environment": "prod", "branches": ["main"],
    "platforms": ["linux/amd64"], "onPush": {"branches": ["main"]}},
  "tool": {"repository": "sperano/tool", "environment": "lab", "branches": ["main"],
    "platforms": ["linux/arm64"]},
  "extra": {"repository": "sperano/extra", "environment": "lab", "branches": ["main"],
    "platforms": ["linux/arm64"]}
}`

type harness struct {
	s *buildqueue.Scheduler
	// store is the scheduler's store; db the database under it, and raw
	// its builds table outside any transaction.
	store  buildqueue.Store
	db     *store.Store
	dbURL  string
	raw    store.ImageBuilds
	clock  *buildqueuetest.Clock
	runner *buildqueuetest.Runner
	heads  *buildqueuetest.Heads
	cat    *buildcatalog.Catalog
}

// eachStore runs fn on a scheduler over a database of its own (skipped
// without the PostgreSQL suite: scripts/test-postgres.sh).
func eachStore(t *testing.T, fn func(t *testing.T, h *harness), opts ...buildqueue.Option) {
	t.Helper()
	fn(t, newHarness(t, nil, opts...))
}

// newHarness opens a database and wraps its Store with wrap (nil: none).
func newHarness(t *testing.T, wrap func(buildqueue.Store) buildqueue.Store, opts ...buildqueue.Option) *harness {
	t.Helper()
	db, dbURL := storetest.Open(t)
	var st buildqueue.Store = buildqueue.PG{Store: db}
	if wrap != nil {
		st = wrap(st)
	}
	h := &harness{store: st, db: db, dbURL: dbURL, raw: db.ImageBuilds(), clock: buildqueuetest.NewClock(t0),
		runner: &buildqueuetest.Runner{}, heads: buildqueuetest.NewHeads()}
	h.cat = mustCatalog(t)
	h.s = buildqueue.New(st, h.runner, h.heads, h.cat, h.clock, opts...)
	return h
}

func (h *harness) catalog() *buildcatalog.Catalog { return h.cat }

// mustCatalog loads testCatalog.
func mustCatalog(t *testing.T) *buildcatalog.Catalog {
	t.Helper()
	cat, err := buildcatalog.Load([]byte(testCatalog))
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func manual(id, image, env string) buildqueue.Request {
	return buildqueue.Request{ID: id, Image: image, Environment: env, Kind: store.BuildManual,
		Ref: "main", RequestedBy: "eric", Source: store.BuildSourceAPI}
}

func push(id, branch, sha string) buildqueue.Request {
	return buildqueue.Request{ID: id, Image: "app", Environment: "prod", Kind: store.BuildBranchHead,
		Branch: branch, SHA: sha, RequestedBy: "github", Source: store.BuildSourcePush}
}

// passChecks makes app's required checks pass on sha.
func (h *harness) passChecks(sha string) {
	h.heads.Set("sperano/app", sha,
		buildqueue.CheckRun{Name: "test", Status: "completed", Conclusion: "success"},
		buildqueue.CheckRun{Name: "lint", Status: "completed", Conclusion: "success"})
}

func (h *harness) submit(t *testing.T, r buildqueue.Request) store.ImageBuild {
	t.Helper()
	b, _, err := h.s.Submit(context.Background(), r)
	if err != nil {
		t.Fatalf("Submit(%s): %v", r.ID, err)
	}
	return b
}

func (h *harness) tick(t *testing.T) {
	t.Helper()
	if err := h.s.Tick(context.Background(), h.clock.Now()); err != nil {
		t.Fatalf("Tick: %v", err)
	}
}

func (h *harness) complete(t *testing.T, id string, status buildqueue.Status, reason string) {
	t.Helper()
	if err := h.s.Completed(context.Background(), id, buildqueue.Result{Status: status, Reason: reason}); err != nil {
		t.Fatalf("Completed(%s): %v", id, err)
	}
}

func (h *harness) get(t *testing.T, id string) store.ImageBuild {
	t.Helper()
	b, err := h.s.Get(context.Background(), id)
	if err != nil {
		t.Fatalf("Get(%s): %v", id, err)
	}
	return b
}

// insert stores b as is, for states Submit cannot reach directly.
func (h *harness) insert(t *testing.T, b store.ImageBuild) {
	t.Helper()
	if err := h.raw.Insert(context.Background(), b); err != nil {
		t.Fatalf("Insert(%s): %v", b.ID, err)
	}
}

func (h *harness) activeIDs(t *testing.T) []string {
	t.Helper()
	active, err := h.raw.ListActive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return ids(active)
}

func ids(bs []store.ImageBuild) []string {
	out := []string{}
	for _, b := range bs {
		out = append(out, b.ID)
	}
	return out
}

func wantState(t *testing.T, b store.ImageBuild, state store.BuildState, reason string) {
	t.Helper()
	if b.State != state || b.Reason != reason {
		t.Fatalf("%s: state %s reason %q, want %s %q", b.ID, b.State, b.Reason, state, reason)
	}
}

func wantTime(t *testing.T, field string, got *time.Time, want time.Time) {
	t.Helper()
	if got == nil || !got.Equal(want) {
		t.Fatalf("%s = %v, want %v", field, got, want)
	}
}

func wantNil(t *testing.T, field string, got *time.Time) {
	t.Helper()
	if got != nil {
		t.Fatalf("%s = %v, want nil", field, *got)
	}
}

func wantErr(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("err = %v, want %v", err, target)
	}
}

// with returns a scheduler over h's database and clock made with opts,
// with a runner and heads of its own.
func (h *harness) with(opts ...buildqueue.Option) *harness {
	o := &harness{store: h.store, db: h.db, dbURL: h.dbURL, raw: h.raw, clock: h.clock, cat: h.cat,
		runner: &buildqueuetest.Runner{}, heads: buildqueuetest.NewHeads()}
	o.s = buildqueue.New(o.store, o.runner, o.heads, h.catalog(), o.clock, opts...)
	return o
}

// hookStore is a Store passing each transaction through wrap.
type hookStore struct {
	buildqueue.Store
	wrap func(buildqueue.Tx) buildqueue.Tx
}

func (s hookStore) Locked(ctx context.Context, fn func(buildqueue.Tx) error) error {
	return s.Store.Locked(ctx, func(tx buildqueue.Tx) error { return fn(s.wrap(tx)) })
}

func (s hookStore) Fenced(ctx context.Context, l store.WorkerLease, fn func(buildqueue.Tx) error) error {
	return s.Store.Fenced(ctx, l, func(tx buildqueue.Tx) error { return fn(s.wrap(tx)) })
}

func row(id, image string, state store.BuildState, sec int) store.ImageBuild {
	return store.ImageBuild{ID: id, Image: image, Environment: "prod", Kind: store.BuildManual, Ref: "main",
		State: state, RequestedBy: "eric", Source: store.BuildSourceAPI, CreatedAt: t0.Add(time.Duration(sec) * time.Second)}
}

func headRow(id, branch string, state store.BuildState) store.ImageBuild {
	b := row(id, "app", state, 0)
	b.Kind, b.Branch, b.SHA, b.Ref = store.BuildBranchHead, branch, shaA, shaA
	return b
}
