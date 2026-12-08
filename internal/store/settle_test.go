package store_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// settleChange is the retraction's change of task 5: running to
// waiting_on_you.
var settleChange = route.StatusChange{TaskID: 5, Status: route.StatusWaitingOnYou, From: []string{route.StatusRunning}}

const settleProjection = "project-status:vikunja/task/5:waiting_on_you vikunja-projection/gordon"

// TestSettleTaskStatus: the change is written, its projection queued on
// the generation's row, only when busy, given the task's responders,
// reports none answering; busy's error is returned and writes nothing.
func TestSettleTaskStatus(t *testing.T) {
	errBusy := errors.New("lookup failed")
	for _, c := range []struct {
		name    string
		busy    bool
		err     error
		want    store.TaskStatus
		project []string
	}{
		{"idle", false, nil, store.StatusWaitingOnYou, []string{settleProjection}},
		{"busy", true, nil, store.StatusRunning, nil},
		{"error", false, errBusy, store.StatusRunning, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			syncAs(t, s, dbURL, taskRow(5, store.StatusRunning))
			id := seedResponder(t, dbURL, "cancelled", "vikunja-followup", 5, "finished", store.ActionDone)
			storetest.Exec(t, dbURL, `UPDATE runs SET task_exists = true WHERE name = 'cancelled'`)
			var seen []store.Responder
			err := s.SettleTaskStatus(ctx, id, settleChange, func(_ context.Context, rs []store.Responder) (bool, error) {
				seen = rs
				return c.busy, c.err
			})
			if !errors.Is(err, c.err) {
				t.Fatalf("SettleTaskStatus = %v, want %v", err, c.err)
			}
			if want := []store.Responder{{Name: "cancelled", InboxID: id, Finished: true}}; !reflect.DeepEqual(seen, want) {
				t.Fatalf("busy given %+v, want %+v", seen, want)
			}
			if st := statusOf(t, s); st != c.want {
				t.Fatalf("status %q, want %q", st, c.want)
			}
			if p := projections(t, dbURL, id); !slices.Equal(p, c.project) {
				t.Fatalf("projections %v, want %v", p, c.project)
			}
		})
	}
}

// TestDecisionWaitsForSettle: a decision whose status change leaves the
// row's status as it is (a follow-up on a running task) still waits for
// a settle under way, then writes its status after it: the settle's
// older view never overwrites the decision's.
func TestDecisionWaitsForSettle(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncAs(t, s, dbURL, taskRow(5, store.StatusRunning))
	gen := seedResponder(t, dbURL, "retracted", "vikunja-followup", 5, "finished", store.ActionDone)
	accept(t, s, "k")
	lease := claimOne(t, s, "w").Lease
	inBusy, release := make(chan struct{}), make(chan struct{})
	released := false
	unblock := func() {
		if !released {
			released = true
			close(release)
		}
	}
	defer unblock() // a failure below still ends the settle's transaction
	settled := make(chan error, 1)
	go func() {
		settled <- s.SettleTaskStatus(ctx, gen, settleChange, func(context.Context, []store.Responder) (bool, error) {
			close(inBusy)
			<-release
			return false, nil
		})
	}()
	<-inBusy
	dec := ignored()
	dec.StatusChange = &route.StatusChange{TaskID: 5, Status: route.StatusRunning,
		From: []string{route.StatusRunning, route.StatusWaitingOnYou}}
	completed := make(chan error, 1)
	go func() {
		_, err := s.Complete(ctx, lease, dec)
		completed <- err
	}()
	waitForLockedSession(t, dbURL, completed)
	unblock()
	if err := <-settled; err != nil {
		t.Fatal(err)
	}
	if err := <-completed; err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, s); st != store.StatusRunning {
		t.Fatalf("status %q, want the decision's running, written after the settle", st)
	}
}

// TestSettleSeesADecisionsRun: a settle that waits for a decision's
// transaction holding the task's row sees the run it recorded.
func TestSettleSeesADecisionsRun(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncAs(t, s, dbURL, taskRow(5, store.StatusRunning))
	gen := seedResponder(t, dbURL, "retracted", "vikunja-followup", 5, "finished", store.ActionDone)
	next := seedResponder(t, dbURL, "unrelated", "vikunja-followup", 55, "finished", store.ActionDone)
	holder, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(ctx)
	tx, err := holder.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := tx.Exec(ctx, `SELECT 1 FROM tasks WHERE vikunja_id = 5 FOR NO KEY UPDATE`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO runs (name, family, inbox_id, identity, profile, state)
		VALUES ('queued', 'vikunja-followup', $1, jsonb_build_object('task_id', 5), '{}', 'submitting')`, next); err != nil {
		t.Fatal(err)
	}
	var seen []store.Responder
	settled := make(chan error, 1)
	go func() {
		settled <- s.SettleTaskStatus(ctx, gen, settleChange, func(_ context.Context, rs []store.Responder) (bool, error) {
			seen = rs
			return len(rs) > 0, nil
		})
	}()
	waitForLockedSession(t, dbURL, settled)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-settled; err != nil {
		t.Fatal(err)
	}
	if want := []store.Responder{{Name: "queued", InboxID: next}}; !reflect.DeepEqual(seen, want) {
		t.Fatalf("busy given %+v, want the decision's run %+v", seen, want)
	}
	if st := statusOf(t, s); st != store.StatusRunning {
		t.Fatalf("status %q, want running", st)
	}
}

// waitForLockedSession waits until a session of the database waits on a
// lock (a row's or an advisory one); done reports the waiter returning
// first, which fails.
func waitForLockedSession(t *testing.T, dbURL string, done <-chan error) {
	t.Helper()
	deadline := time.Now().Add(lockWaitGuard)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatalf("returned (%v) without waiting for the lock", err)
		default:
		}
		if count(t, dbURL, `SELECT count(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND datname = current_database()`) > 0 {
			return
		}
		time.Sleep(admissionPoll)
	}
	t.Fatal("no session waits on a lock")
}
