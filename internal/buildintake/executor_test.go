package buildintake_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildintake"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

var ctx = context.Background()

func pushRequest(id, branch, sha string) buildrequest.Request {
	return buildrequest.Request{ID: id, Image: "app", Environment: "prod", Kind: buildrequest.KindBranchHead,
		Branch: branch, SHA: sha, RequestedBy: "github:eric", Source: buildrequest.SourcePush}
}

func TestExecutorQueuesAPushRequest(t *testing.T) {
	s, _ := scheduler(t)
	ex := buildintake.Executor{Queue: s}
	a := pushRequest("push-1", "main", shaA).Action()
	if done, err := ex.Recover(ctx, a); done || err != nil {
		t.Fatalf("Recover before = %v, %v; want false", done, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	b, err := s.Get(ctx, "push-1")
	if err != nil {
		t.Fatal(err)
	}
	if b.Kind != store.BuildBranchHead || b.Source != store.BuildSourcePush || b.Branch != "main" || b.SHA != shaA ||
		b.RequestedBy != "github:eric" || b.State != store.BuildQueued {
		t.Fatalf("build = %+v", b)
	}
	if done, err := ex.Recover(ctx, a); !done || err != nil {
		t.Fatalf("Recover after = %v, %v; want true", done, err)
	}
	// Executing it again changes nothing.
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
}

func TestExecutorRecoversAMergedRequest(t *testing.T) {
	s, _ := scheduler(t)
	ex := buildintake.Executor{Queue: s}
	// push-2 is the pending row of dev; push-3, a newer head of dev,
	// merges into it.
	for _, r := range []buildrequest.Request{pushRequest("push-2", "dev", shaA), pushRequest("push-3", "dev", shaB)} {
		if err := ex.Execute(ctx, r.Action()); err != nil {
			t.Fatal(err)
		}
	}
	b, err := s.Get(ctx, "push-3")
	if err != nil || b.ID != "push-2" || !slices.Equal(b.MergedIDs, []string{"push-3"}) || b.SHA != shaB {
		t.Fatalf("Get(push-3) = %+v, %v; want push-2 holding push-3 at %s", b, err, shaB)
	}
	if done, err := ex.Recover(ctx, pushRequest("push-3", "dev", shaB).Action()); !done || err != nil {
		t.Fatalf("Recover(merged) = %v, %v; want true", done, err)
	}
}

func TestExecutorQueuesAManualRequest(t *testing.T) {
	s, _ := scheduler(t)
	r := buildrequest.Request{ID: "req-1", Image: "tool", Environment: "lab", Kind: buildrequest.KindManual,
		Ref: "v1", RequestedBy: "eric", Source: buildrequest.SourceAPI}
	if err := (buildintake.Executor{Queue: s}).Execute(ctx, r.Action()); err != nil {
		t.Fatal(err)
	}
	b, err := s.Get(ctx, "req-1")
	if err != nil || b.Kind != store.BuildManual || b.Source != store.BuildSourceAPI || b.Ref != "v1" {
		t.Fatalf("build = %+v, %v", b, err)
	}
}

func TestExecutorRefusalsArePermanent(t *testing.T) {
	s, _ := scheduler(t)
	ex := buildintake.Executor{Queue: s}
	unknown := pushRequest("push-1", "main", shaA)
	unknown.Image = "gone"
	otherBranch := pushRequest("push-2", "release", shaA)
	badID := pushRequest("Push-3", "main", shaA)
	wrongEnv := pushRequest("push-4", "main", shaA)
	wrongEnv.Environment = "lab"
	reused := buildrequest.Request{ID: "req-1", Image: "tool", Environment: "lab", Kind: buildrequest.KindManual,
		Ref: "v1", RequestedBy: "eric", Source: buildrequest.SourceAPI}
	if err := ex.Execute(ctx, reused.Action()); err != nil {
		t.Fatal(err)
	}
	reused.Image, reused.Environment = "app", "prod"
	cases := map[string]struct {
		a    action.Action
		want error
	}{
		"unknown image":   {unknown.Action(), buildcatalog.ErrUnknownImage},
		"wrong env":       {wrongEnv.Action(), buildcatalog.ErrWrongEnvironment},
		"reused id":       {reused.Action(), buildqueue.ErrInvalidRequest},
		"not a branch":    {otherBranch.Action(), buildqueue.ErrInvalidRequest},
		"invalid row":     {badID.Action(), store.ErrBuildInvalid},
		"malformed":       {action.QueueBuild("app", "prod", "x", "{"), nil},
		"target mismatch": {action.QueueBuild("tool", "lab", "push-1", pushRequest("push-1", "main", shaA).Action().Detail), nil},
	}
	for name, tc := range cases {
		err := ex.Execute(ctx, tc.a)
		if !outcome.IsPermanent(err) || (tc.want != nil && !errors.Is(err, tc.want)) {
			t.Errorf("%s: Execute = %v, want a permanent error", name, err)
		}
	}
	if _, err := ex.Recover(ctx, action.QueueBuild("app", "prod", "x", "{")); !outcome.IsPermanent(err) {
		t.Errorf("Recover(malformed) = %v, want a permanent error", err)
	}
	// The id is tool's build, not app's: the reused request is not queued.
	if done, err := ex.Recover(ctx, reused.Action()); done || err != nil {
		t.Errorf("Recover(reused id) = %v, %v; want false", done, err)
	}
}

// failingQueue fails every call with err, as a store outage does.
type failingQueue struct{ err error }

func (q failingQueue) Submit(context.Context, buildqueue.Request) (store.ImageBuild, buildqueue.Outcome, error) {
	return store.ImageBuild{}, "", q.err
}

func (q failingQueue) Get(context.Context, string) (store.ImageBuild, error) {
	return store.ImageBuild{}, q.err
}

// TestExecutorRetriesAStoreError: an error the scheduler may not repeat
// (its store down) is retried, not dead-lettered.
func TestExecutorRetriesAStoreError(t *testing.T) {
	outage := errors.New("connection refused")
	ex := buildintake.Executor{Queue: failingQueue{outage}}
	a := pushRequest("push-1", "main", shaA).Action()
	if err := ex.Execute(ctx, a); !errors.Is(err, outage) || outcome.IsPermanent(err) ||
		err.Error() != "queueing image build push-1: connection refused" {
		t.Fatalf("Execute = %v, want a retryable error", err)
	}
	if done, err := ex.Recover(ctx, a); done || !errors.Is(err, outage) || outcome.IsPermanent(err) {
		t.Fatalf("Recover = %v, %v; want the retryable error", done, err)
	}
}
