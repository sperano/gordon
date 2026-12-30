package store_test

import (
	"context"
	"sync"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// observeEnd records runName's generation id ended (Succeeded) and
// returns whether this call recorded the end.
func observeEnd(t *testing.T, s *store.Store, id int64) bool {
	t.Helper()
	ended, err := s.ObserveRun(ctx, runName, id, true, kelos.PhaseSucceeded)
	if err != nil {
		t.Fatal(err)
	}
	return ended
}

// TestObserveRunReportsTheEndOnce: only the observation that records a
// run finished reports its end: not a running one, not a second
// observation of the end, not the Task's cleanup since, and not another
// generation's.
func TestObserveRunReportsTheEndOnce(t *testing.T) {
	s, _ := storetest.Open(t)
	id := recorded(t, s, "k1", "vikunja/comment/1", withTask("p"))
	if ended, err := s.ObserveRun(ctx, runName, id, true, kelos.PhaseRunning); err != nil || ended {
		t.Fatalf("running observation = %v, %v; want no end", ended, err)
	}
	if ended, err := s.ObserveRun(ctx, runName, id+1, false, ""); err != nil || ended {
		t.Fatalf("another generation's observation = %v, %v; want no end", ended, err)
	}
	if !observeEnd(t, s, id) {
		t.Fatal("the observation that finished the run reported no end")
	}
	if observeEnd(t, s, id) {
		t.Fatal("a second observation of the end reported it again")
	}
	if ended, err := s.ObserveRun(ctx, runName, id, false, ""); err != nil || ended {
		t.Fatalf("cleanup of a finished run's Task = %v, %v; want no end", ended, err)
	}
}

// replicas is how many observers record one run's end at once.
const replicas = 2

// TestObserveRunEndToldToOneReplica: replicas recording the same run's
// end at once (each worker replica observes every run) are told of it
// once between them, so the hooks after the record run once.
func TestObserveRunEndToldToOneReplica(t *testing.T) {
	s, _ := storetest.Open(t)
	id := recorded(t, s, "k1", "vikunja/comment/1", withTask("p"))
	ends := make([]bool, replicas)
	errs := make([]error, replicas)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range replicas {
		wg.Go(func() {
			<-start
			ends[i], errs[i] = s.ObserveRun(ctx, runName, id, true, kelos.PhaseSucceeded)
		})
	}
	close(start)
	wg.Wait()
	told := 0
	for i := range replicas {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if ends[i] {
			told++
		}
	}
	if told != 1 {
		t.Fatalf("%d replicas told of the end, want 1", told)
	}
}

// TestChangeRunStatusAfterTheRecordedEnd: a run's end moves its task's
// status while the run is not recorded finished; once another replica
// recorded it, a replica whose read of the run is older changes nothing,
// so the status the task's next run set stays.
func TestChangeRunStatusAfterTheRecordedEnd(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncAs(t, s, dbURL, taskRow(5, store.StatusRunning))
	id := recorded(t, s, "k1", "vikunja/comment/1", withTask("p"))
	end := route.StatusChange{TaskID: 5, Status: route.StatusWaitingOnYou,
		From: []string{route.StatusQueued, route.StatusRunning}}
	if err := s.ChangeRunStatus(ctx, runName, id, end); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, s); st != store.StatusWaitingOnYou {
		t.Fatalf("status %q after the first replica's hook, want waiting_on_you", st)
	}
	observeEnd(t, s, id)
	// The task's next run started.
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'running' WHERE id = 5`)
	if err := s.ChangeRunStatus(ctx, runName, id, end); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, s); st != store.StatusRunning {
		t.Fatalf("status %q after a stale replica's hook, want the next run's running", st)
	}
}

// TestWithConflictPassSerializesPasses: a second pass waits on the lock
// while the first holds it, and runs once the first returns.
func TestWithConflictPassSerializesPasses(t *testing.T) {
	s, dbURL := storetest.Open(t)
	entered := make(chan struct{})
	done := make(chan error, 1)
	err := s.WithConflictPass(ctx, func(context.Context) error {
		go func() {
			done <- s.WithConflictPass(ctx, func(context.Context) error { close(entered); return nil })
		}()
		waitForLockWaiter(t, dbURL)
		select {
		case <-entered:
			t.Error("a second pass ran while the first held the lock")
		default:
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("second pass: %v", err)
	}
	select {
	case <-entered:
	default:
		t.Fatal("the second pass returned without running")
	}
}
