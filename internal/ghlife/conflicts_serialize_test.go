package ghlife

import (
	"context"
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/upstream"
)

// serializedReconciler is the conflict scan of TestConflictQueuedOnce's
// pull request in conflict, its passes run under lock.
func serializedReconciler(lock func(context.Context, func(context.Context) error) error) (*ConflictReconciler, *conflictInbox) {
	pr := conflictPR(vigie, 4, "kelos/task-7", "main")
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(pr)},
		fresh: map[string]event.PullRequest{prKey(vigie, 4): dirty(pr)}}
	s := &conflictInbox{agents: map[int64]string{7: "gpt-sol"}, projects: map[int64]string{7: "vigie"}}
	c := conflictReconciler(g, s, "vigie")
	c.Serialize = lock
	return c, s
}

// TestConflictPassRunsUnderSerialize: the whole pass, from counting the
// room to queuing, runs inside Serialize (the lock every replica's
// passes share), so no other replica counts the same room meanwhile.
func TestConflictPassRunsUnderSerialize(t *testing.T) {
	var s *conflictInbox
	calls, queuedInside := 0, 0
	c, s := serializedReconciler(func(ctx context.Context, fn func(context.Context) error) error {
		calls++
		err := fn(ctx)
		queuedInside = len(s.queued)
		return err
	})
	if err := c.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || queuedInside != 1 || len(s.queued) != 1 {
		t.Fatalf("Serialize called %d times, %d queued inside it, %d in all; want 1, 1, 1", calls, queuedInside,
			len(s.queued))
	}
}

// TestConflictPassLockFailure: a pass whose lock cannot be taken (its
// wait cut, the database down) queues nothing and is counted failed.
func TestConflictPassLockFailure(t *testing.T) {
	down := errors.New("lock session refused")
	c, s := serializedReconciler(func(context.Context, func(context.Context) error) error { return down })
	if err := c.Once(context.Background()); !errors.Is(err, down) {
		t.Fatalf("Once = %v, want the lock's error", err)
	}
	if len(s.queued) != 0 {
		t.Fatalf("queued %+v without the lock", s.queued)
	}
	if n := testutil.ToFloat64(c.Metrics.ConflictReconciles.WithLabelValues(ReconcileError)); n != 1 {
		t.Fatalf("failed passes counted %v, want 1", n)
	}
}
