package buildintake_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildintake"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestReconcileQueuesNewHeadsOfCoalescingImages(t *testing.T) {
	s, _ := scheduler(t)
	h := &heads{sha: map[string]string{"sperano/app main": shaA, "sperano/app dev": shaB}}
	r := &buildintake.Reconciler{Heads: h, Queue: s, Catalog: catalog(t), Log: quiet}
	if err := r.Once(ctx); err != nil {
		t.Fatal(err)
	}
	// plain does not coalesce and tool has no onPush: neither is read.
	if want := []string{"sperano/app main", "sperano/app dev"}; !slices.Equal(h.read, want) {
		t.Fatalf("read %v, want %v", h.read, want)
	}
	for branch, sha := range map[string]string{"main": shaA, "dev": shaB} {
		id := buildrequest.HeadID("reconcile", "app", "prod", sha)
		b, err := s.Get(ctx, id)
		if err != nil || b.Branch != branch || b.SHA != sha || b.Source != store.BuildSourceReconcile ||
			b.RequestedBy != "gordon:reconcile" || b.Kind != store.BuildBranchHead {
			t.Fatalf("Get(%s) = %+v, %v", id, b, err)
		}
	}
}

func TestReconcileLeavesAKnownHead(t *testing.T) {
	s, _ := scheduler(t)
	// A push already queued main's head.
	if _, _, err := s.Submit(ctx, buildintake.Request(pushRequest("push-1", "main", shaA))); err != nil {
		t.Fatal(err)
	}
	h := &heads{sha: map[string]string{"sperano/app main": shaA, "sperano/app dev": shaA}}
	r := &buildintake.Reconciler{Heads: h, Queue: s, Catalog: catalog(t), Log: quiet}
	if err := r.Once(ctx); err != nil {
		t.Fatal(err)
	}
	// main's head is pending already: no row of its own.
	if _, err := s.Get(ctx, buildrequest.HeadID("reconcile", "app", "prod", shaA)); !errors.Is(err, store.ErrBuildNotFound) {
		t.Fatalf("reconcile row of a known head: %v, want none", err)
	}
}

func TestReconcileGoesOnPastABranchError(t *testing.T) {
	s, _ := scheduler(t)
	boom := errors.New("boom")
	h := &heads{sha: map[string]string{"sperano/app dev": shaB}, fail: map[string]error{"sperano/app main": boom}}
	r := &buildintake.Reconciler{Heads: h, Queue: s, Catalog: catalog(t), Log: quiet}
	err := r.Once(ctx)
	if !errors.Is(err, boom) || err.Error() != "app main: boom" {
		t.Fatalf("Once = %v, want app main: boom", err)
	}
	if _, err := s.Get(ctx, buildrequest.HeadID("reconcile", "app", "prod", shaB)); err != nil {
		t.Fatalf("dev's head after main's error: %v", err)
	}
}

// fakeQueue is a NewHeads that records each request and answers outcome,
// or err for a request whose branch is listed in fail.
type fakeQueue struct {
	outcome buildqueue.Outcome
	fail    map[string]error
	got     []buildqueue.Request
}

func (q *fakeQueue) SubmitNewHead(_ context.Context, r buildqueue.Request) (store.ImageBuild, buildqueue.Outcome, error) {
	q.got = append(q.got, r)
	if err := q.fail[r.Branch]; err != nil {
		return store.ImageBuild{}, "", err
	}
	return store.ImageBuild{ID: r.ID}, q.outcome, nil
}

// TestReconcileSkipsAVanishedBranch: a branch GitHub no longer has
// (404) is reported, queues nothing, and the next branch is still
// queued; no database needed.
func TestReconcileSkipsAVanishedBranch(t *testing.T) {
	gone := &upstream.Error{Provider: upstream.ProviderGitHub, Class: upstream.NotFound, Err: errors.New("404 Not Found")}
	h := &heads{sha: map[string]string{"sperano/app dev": shaB}, fail: map[string]error{"sperano/app main": gone}}
	q := &fakeQueue{outcome: buildqueue.OutcomeCreated}
	r := &buildintake.Reconciler{Heads: h, Queue: q, Catalog: catalog(t), Log: quiet}
	err := r.Once(ctx)
	var ue *upstream.Error
	if !errors.As(err, &ue) || ue.Class != upstream.NotFound || !strings.HasPrefix(err.Error(), "app main: ") {
		t.Fatalf("Once = %v, want app main's not_found", err)
	}
	want := []buildqueue.Request{buildintake.Request(buildrequest.ReconcileRequest(appImage(t), "dev", shaB))}
	if !slices.Equal(q.got, want) {
		t.Fatalf("queued %+v, want %+v", q.got, want)
	}
}

// TestReconcileReportsAQueueError: the queue's error on one branch is
// returned, named by image and branch, and the other branch is queued.
func TestReconcileReportsAQueueError(t *testing.T) {
	down := errors.New("connection refused")
	h := &heads{sha: map[string]string{"sperano/app main": shaA, "sperano/app dev": shaB}}
	q := &fakeQueue{outcome: buildqueue.OutcomeKnown, fail: map[string]error{"main": down}}
	r := &buildintake.Reconciler{Heads: h, Queue: q, Catalog: catalog(t), Log: quiet}
	err := r.Once(ctx)
	if !errors.Is(err, down) || err.Error() != "app main: connection refused" {
		t.Fatalf("Once = %v, want app main: connection refused", err)
	}
	if len(q.got) != 2 || q.got[0].Branch != "main" || q.got[1].Branch != "dev" {
		t.Fatalf("queued %+v, want main then dev", q.got)
	}
}

// TestReconcileJoinsEveryBranchError: both branches failing returns
// both errors, in the catalogue's order.
func TestReconcileJoinsEveryBranchError(t *testing.T) {
	boom := errors.New("boom")
	h := &heads{fail: map[string]error{"sperano/app main": boom, "sperano/app dev": boom}}
	q := &fakeQueue{}
	r := &buildintake.Reconciler{Heads: h, Queue: q, Catalog: catalog(t), Log: quiet}
	if err := r.Once(ctx); err == nil || err.Error() != "app main: boom\napp dev: boom" {
		t.Fatalf("Once = %v, want both branches' errors", err)
	}
	if len(q.got) != 0 {
		t.Fatalf("queued %+v, want nothing", q.got)
	}
}

func appImage(t *testing.T) buildcatalog.Image {
	t.Helper()
	for _, img := range catalog(t).Images() {
		if img.Name == "app" {
			return img
		}
	}
	t.Fatal("no app image")
	return buildcatalog.Image{}
}

// TestReconcileLogsOnlyWhatItQueued: a created or merged head is logged,
// a head the key already knows is not.
func TestReconcileLogsOnlyWhatItQueued(t *testing.T) {
	cases := map[buildqueue.Outcome]int{
		buildqueue.OutcomeCreated: 2, buildqueue.OutcomeMerged: 2,
		buildqueue.OutcomeKnown: 0, buildqueue.OutcomeExisting: 0,
	}
	for outcome, want := range cases {
		var out strings.Builder
		h := &heads{sha: map[string]string{"sperano/app main": shaA, "sperano/app dev": shaB}}
		r := &buildintake.Reconciler{Heads: h, Queue: &fakeQueue{outcome: outcome}, Catalog: catalog(t),
			Log: slog.New(slog.NewTextHandler(&out, nil))}
		if err := r.Once(ctx); err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(out.String(), `msg="queued a branch head"`); got != want {
			t.Errorf("%s: logged %d heads, want %d:\n%s", outcome, got, want, out.String())
		}
		if want > 0 && !strings.Contains(out.String(), "outcome="+string(outcome)) {
			t.Errorf("%s: log lacks the outcome:\n%s", outcome, out.String())
		}
	}
}
