package buildqueue_test

import (
	"testing"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildqueue/buildqueuetest"
	"github.com/sperano/gordon/internal/store"
)

// testFlightCatalog: "ios" uploads main to TestFlight with the defaults
// (one attempt), "ios-manual" on request only; "plain" is an image.
const testFlightCatalog = `{
  "ios": {"repository": "sperano/ios", "environment": "prod", "artifact": "testflight",
    "branches": ["main"], "onPush": {"branches": ["main"]}},
  "ios-manual": {"repository": "sperano/ios", "environment": "prod", "artifact": "testflight",
    "branches": ["main"]},
  "plain": {"repository": "sperano/plain", "environment": "prod", "branches": ["main"],
    "platforms": ["linux/amd64"], "onPush": {"branches": ["main"]}}
}`

// withCatalog returns a scheduler over h's database and clock reading
// the catalogue doc, with a runner and heads of its own.
func (h *harness) withCatalog(t *testing.T, doc string) *harness {
	t.Helper()
	cat, err := buildcatalog.Load([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	o := &harness{store: h.store, db: h.db, dbURL: h.dbURL, raw: h.raw, clock: h.clock, cat: cat,
		runner: &buildqueuetest.Runner{}, heads: buildqueuetest.NewHeads()}
	o.s = buildqueue.New(o.store, o.runner, o.heads, cat, o.clock)
	return o
}

func iosPush(id, sha string) buildqueue.Request {
	return buildqueue.Request{ID: id, Image: "ios", Environment: "prod", Kind: store.BuildBranchHead,
		Branch: "main", SHA: sha, RequestedBy: "github", Source: store.BuildSourcePush}
}

func TestSubmitStoresTheEntrysArtifact(t *testing.T) {
	eachStore(t, func(t *testing.T, base *harness) {
		h := base.withCatalog(t, testFlightCatalog)
		cases := []struct {
			req  buildqueue.Request
			want store.BuildArtifact
		}{
			{iosPush("p1", shaA), store.BuildArtifactTestFlight},
			{manual("m1", "ios-manual", "prod"), store.BuildArtifactTestFlight},
			{plainPush("p2", shaA), store.BuildArtifactImage},
			{manual("m2", "plain", "prod"), store.BuildArtifactImage},
		}
		for _, tc := range cases {
			h.submit(t, tc.req)
			if got := h.get(t, tc.req.ID).Artifact; got != tc.want {
				t.Errorf("%s: stored artifact %q, want %q", tc.req.ID, got, tc.want)
			}
		}
	})
}

func TestAFailedTestFlightUploadIsNotRetriedByDefault(t *testing.T) {
	eachStore(t, func(t *testing.T, base *harness) {
		h := base.withCatalog(t, testFlightCatalog)
		h.submit(t, iosPush("p1", shaA))
		h.tick(t)
		h.fail(t, "p1", buildqueue.Result{Reason: "upload refused"})
		b := h.get(t, "p1")
		wantState(t, b, store.BuildFailed, buildqueue.ReasonRetryExhausted)
		if b.Attempt != 1 {
			t.Fatalf("attempt = %d, want 1", b.Attempt)
		}
	})
}

// transient is a failure a manual build is retried after.
var transient = buildqueue.Result{Reason: "github unreachable", FailureClass: buildqueue.FailureGitHubUnreachable}

// A manual build of an entry with no push automation, and one whose
// entry has left the catalogue, take their artifact's default attempts,
// even after a failure a manual build is retried after.
func TestAManualTestFlightUploadTakesTheTestFlightDefaultAttempts(t *testing.T) {
	eachStore(t, func(t *testing.T, base *harness) {
		h := base.withCatalog(t, testFlightCatalog)
		h.submit(t, manual("m1", "ios-manual", "prod"))
		h.tick(t)
		h.fail(t, "m1", transient)
		wantState(t, h.get(t, "m1"), store.BuildFailed, buildqueue.ReasonRetryExhausted)

		h.submit(t, manual("m2", "ios-manual", "prod"))
		h.tick(t)
		gone := h.withCatalog(t, `{"plain": {"repository": "sperano/plain", "environment": "prod",
			"branches": ["main"], "platforms": ["linux/amd64"]}}`)
		gone.fail(t, "m2", transient)
		wantState(t, h.get(t, "m2"), store.BuildFailed, buildqueue.ReasonRetryExhausted)
	})
}

// An image whose entry has left the catalogue keeps the image default.
func TestAnImageBuildOutsideTheCatalogueKeepsTheImageDefaultAttempts(t *testing.T) {
	eachStore(t, func(t *testing.T, base *harness) {
		h := base.withCatalog(t, testFlightCatalog)
		h.submit(t, manual("m1", "plain", "prod"))
		h.tick(t)
		gone := h.withCatalog(t, `{"ios": {"repository": "sperano/ios", "environment": "prod",
			"artifact": "testflight", "branches": ["main"]}}`)
		gone.fail(t, "m1", transient)
		b := h.get(t, "m1")
		if b.State != store.BuildQueued || b.Attempt != 2 {
			t.Fatalf("m1 = %s attempt %d, want queued for attempt 2", b.State, b.Attempt)
		}
	})
}
