package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store/storetest"
)

// lockNotAvailable is Postgres' error for a NOWAIT lock held elsewhere.
const lockNotAvailable = "55P03"

// TestSubtaskDecisionLocksTheTaskRowBeforeTheWake: a decision with
// subtask writes waits for its parent's task row before it locks the
// parent's wake, the order a task-row write (a sync of the parent and
// its subtask, then their wakes) takes: while the row is held elsewhere
// the wake stays free, so the two never deadlock.
func TestSubtaskDecisionLocksTheTaskRowBeforeTheWake(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, subtaskParent, route.StatusWaitingOnYou, 0)
	complete(t, s, "k1", proposals("k1", subtaskParent, true, approved, proposed))
	have, err := s.AgentSubtasksOf(ctx, subtaskParent)
	if err != nil {
		t.Fatal(err)
	}
	holder := rowHolder(t, dbURL)
	acceptRequest(t, s, "go", "command/go")
	lease := claimOne(t, s, "w").Lease
	done := make(chan error, 1)
	go func() {
		_, err := s.Complete(ctx, lease, decide("go", true, have.Items[1].ID))
		done <- err
	}()
	waitForRowWaiter(t, dbURL)
	if err := tryWakeLock(dbURL); err != nil {
		t.Errorf("the parent's wake is locked while its decision waits for the task row: %v", err)
	}
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("decision = %v", err)
	}
}

// rowHolder locks the parent's task row in a transaction the caller
// ends.
func rowHolder(t *testing.T, dbURL string) pgx.Tx {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(ctx) }) //nolint:errcheck // test teardown
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tx.Rollback(ctx) }) //nolint:errcheck // committed by the test
	if _, err := tx.Exec(ctx, `SELECT 1 FROM tasks WHERE task_key = $1 FOR UPDATE`, subtaskParent); err != nil {
		t.Fatal(err)
	}
	return tx
}

// waitForRowWaiter waits until a session waits on a lock.
func waitForRowWaiter(t *testing.T, dbURL string) {
	t.Helper()
	deadline := time.Now().Add(lockWaitGuard)
	for time.Now().Before(deadline) {
		if count(t, dbURL, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock'
			AND datname = current_database()`) > 0 {
			return
		}
		time.Sleep(admissionPoll)
	}
	t.Fatal("no session waits on the task row")
}

// tryWakeLock locks the parent's pending wake without waiting, then
// lets it go: lockNotAvailable when another session holds it.
func tryWakeLock(dbURL string) error {
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer conn.Close(ctx) //nolint:errcheck // probe connection
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM subtask_wakes WHERE parent = $1 AND state = 'pending'
			FOR UPDATE NOWAIT`, subtaskParent).Scan(&id)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == lockNotAvailable {
			return errors.New("wake held by the waiting decision")
		}
		return err
	})
}
