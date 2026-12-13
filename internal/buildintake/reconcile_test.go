package buildintake_test

import (
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/buildintake"
	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/store"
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
