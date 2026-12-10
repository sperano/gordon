package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/store"
)

// lockWaitTimeout bounds the wait for a snooze to queue behind a
// concurrent transaction's row lock.
const lockWaitTimeout = 30 * time.Second

// snoozeBehind starts a snooze until unblocked of Vikunja task id while
// change, written in an open transaction, is not committed yet; once the
// snooze waits on that transaction's lock, it commits and answers the
// snooze's result. whileWaiting, when not nil, runs in that transaction
// once the snooze waits, before the commit. A snooze that returns before
// the commit fails t.
func snoozeBehind(t *testing.T, web *store.Store, dbURL string, id int64, whileWaiting func(pgx.Tx),
	change string, args ...any) error {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a no-op once committed
	if _, err := tx.Exec(ctx, change, args...); err != nil {
		t.Fatal(err)
	}
	gid := gordonID(t, web, id)
	done := make(chan error, 1)
	go func() {
		_, err := web.SnoozeTask(ctx, gid, store.Snooze{ForBlockers: true})
		done <- err
	}()
	awaitLockWaiter(t, dbURL, done)
	if whileWaiting != nil {
		whileWaiting(tx)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return <-done
}

// awaitLockWaiter returns once a session of dbURL's database waits on a
// lock, and fails t when done answers first.
func awaitLockWaiter(t *testing.T, dbURL string, done <-chan error) {
	t.Helper()
	wctx, cancel := context.WithTimeout(ctx, lockWaitTimeout)
	defer cancel()
	conn, err := pgx.Connect(wctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tick := time.NewTicker(lockPollInterval)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			t.Fatalf("snooze returned %v without waiting for the concurrent change", err)
		case <-tick.C:
		}
		var waiting bool
		if err := conn.QueryRow(wctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
	}
}

func TestSnoozeUntilUnblockedWaitsForBlockerSettling(t *testing.T) {
	_, web, dbURL := snoozeStore(t)
	err := snoozeBehind(t, web, dbURL, 101, nil, `UPDATE tasks SET status = 'done' WHERE vikunja_id = 102`)
	if !errors.Is(err, store.ErrNoOpenBlocker) {
		t.Fatalf("err = %v, want ErrNoOpenBlocker: the blocker got done first", err)
	}
	if sn, blockers := snoozeOf(t, web, 101); sn != (store.Snooze{}) || blockers != 0 {
		t.Fatalf("101 = %+v with %d open blockers, want no snooze and none", sn, blockers)
	}
}

// A blocker's status change holds the blocker's row when its settle
// trigger locks the blocked task: a snooze waiting on that blocker must
// not hold the blocked task, or the two deadlock.
func TestSnoozeWaitingOnBlockerLeavesBlockedTaskFree(t *testing.T) {
	_, web, dbURL := snoozeStore(t)
	err := snoozeBehind(t, web, dbURL, 101, func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM tasks WHERE vikunja_id = 101 FOR UPDATE NOWAIT`); err != nil {
			t.Fatalf("locking 101 behind the waiting snooze: %v", err)
		}
	}, `UPDATE tasks SET status = 'done' WHERE vikunja_id = 102`)
	if !errors.Is(err, store.ErrNoOpenBlocker) {
		t.Fatalf("err = %v, want ErrNoOpenBlocker: the blocker got done first", err)
	}
}

func TestSnoozeUntilUnblockedWaitsForRelationRemoval(t *testing.T) {
	_, web, dbURL := snoozeStore(t)
	err := snoozeBehind(t, web, dbURL, 101, nil, `DELETE FROM task_relations WHERE kind = 'blocked_by'
		AND task_id = (SELECT id FROM tasks WHERE vikunja_id = 101)`)
	if !errors.Is(err, store.ErrNoOpenBlocker) {
		t.Fatalf("err = %v, want ErrNoOpenBlocker: the relation went first", err)
	}
	if sn, blockers := snoozeOf(t, web, 101); sn != (store.Snooze{}) || blockers != 0 {
		t.Fatalf("101 = %+v with %d open blockers, want no snooze and none", sn, blockers)
	}
}

func TestBlockerRelationRemovedKeepsSnoozeHeldByAnother(t *testing.T) {
	owner, web, _ := snoozeStore(t)
	if _, err := owner.SyncTasks(ctx, []store.TaskRow{taskRow(101, store.StatusBacklog)}, []store.TaskRelation{
		{Task: 101, Kind: store.RelationBlockedBy, Other: 102}, {Task: 101, Kind: store.RelationBlockedBy, Other: 104}}); err != nil {
		t.Fatal(err)
	}
	snooze(t, web, 101, store.Snooze{ForBlockers: true})
	if _, err := owner.SyncTasks(ctx, []store.TaskRow{taskRow(101, store.StatusBacklog)}, []store.TaskRelation{
		{Task: 101, Kind: store.RelationBlockedBy, Other: 104}}); err != nil {
		t.Fatal(err)
	}
	if sn, blockers := snoozeOf(t, web, 101); !sn.ForBlockers || blockers != 1 {
		t.Fatalf("101 = %+v with %d open blockers, want still snoozed behind 104", sn, blockers)
	}
}

func TestSnoozeUnblockHelperNotCallable(t *testing.T) {
	_, _, dbURL, name := webRole(t)
	deniedAs(t, dbURL, name, `SELECT task_snooze_unblock(ARRAY[]::bigint[])`)
}
