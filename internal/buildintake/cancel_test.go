package buildintake_test

import (
	"context"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildintake"
	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

func manualRequest(id string) buildrequest.Request {
	return buildrequest.Request{ID: id, Image: "tool", Environment: "lab", Kind: buildrequest.KindManual,
		Ref: "v1", RequestedBy: "eric", Source: buildrequest.SourceAPI}
}

func TestCancelExecutorCancelsAQueuedBuild(t *testing.T) {
	s, _ := scheduler(t)
	if err := (buildintake.Executor{Queue: s}).Execute(ctx, manualRequest("req-1").Action()); err != nil {
		t.Fatal(err)
	}
	ex := buildintake.CancelExecutor{Queue: s}
	a := action.CancelBuild("tool", "lab", "req-1", "eric", "web-c-1")
	if done, err := ex.Recover(ctx, a); done || err != nil {
		t.Fatalf("Recover before = %v, %v; want false", done, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	b, err := s.Get(ctx, "req-1")
	if err != nil || b.State != store.BuildCancelled || b.CancelledBy != "eric" {
		t.Fatalf("build = %+v, %v; want cancelled by eric", b, err)
	}
	if done, err := ex.Recover(ctx, a); !done || err != nil {
		t.Fatalf("Recover after = %v, %v; want true", done, err)
	}
	// A retry finds it finished: nothing left to cancel, no error.
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatalf("Execute again = %v, want nil", err)
	}
}

// TestCancelExecutorOfAMissingBuild: a build gone has nothing to cancel.
func TestCancelExecutorOfAMissingBuild(t *testing.T) {
	s, _ := scheduler(t)
	ex := buildintake.CancelExecutor{Queue: s}
	a := action.CancelBuild("tool", "lab", "req-9", "eric", "web-c-1")
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatalf("Execute = %v, want nil", err)
	}
	if done, err := ex.Recover(ctx, a); !done || err != nil {
		t.Fatalf("Recover = %v, %v; want true", done, err)
	}
}

func (q failingQueue) CancelBy(context.Context, string, string) (store.ImageBuild, error) {
	return store.ImageBuild{}, q.err
}

// TestCancelExecutorRetriesAStoreError: a failure other than a finished
// or missing build is retried, not permanent.
func TestCancelExecutorRetriesAStoreError(t *testing.T) {
	boom := errors.New("connection refused")
	ex := buildintake.CancelExecutor{Queue: failingQueue{err: boom}}
	a := action.CancelBuild("tool", "lab", "req-1", "eric", "web-c-1")
	if err := ex.Execute(ctx, a); !errors.Is(err, boom) || outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want boom, retried", err)
	}
	if done, err := ex.Recover(ctx, a); done || !errors.Is(err, boom) {
		t.Fatalf("Recover = %v, %v; want boom", done, err)
	}
}

func TestCancelExecutorRefusesAnotherAction(t *testing.T) {
	ex := buildintake.CancelExecutor{Queue: failingQueue{}}
	for name, a := range map[string]action.Action{
		"another kind": manualRequest("req-1").Action(),
		"bad id":       action.CancelBuild("tool", "lab", "Req 1", "eric", "web-c-1"),
	} {
		t.Run(name, func(t *testing.T) {
			if err := ex.Execute(ctx, a); !outcome.IsPermanent(err) {
				t.Fatalf("Execute = %v, want permanent", err)
			}
			if _, err := ex.Recover(ctx, a); !outcome.IsPermanent(err) {
				t.Fatalf("Recover = %v, want permanent", err)
			}
		})
	}
}
