package store_test

import (
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// deleteOf is a decision deleting Vikunja task task, as a delete command
// makes it.
func deleteOf(task int64) route.Decision {
	dec := ignored()
	dec.StatusChange = &route.StatusChange{TaskID: task, Status: route.StatusWontDo, From: route.OpenStatuses,
		Delete: true}
	return dec
}

// boardIDs are the Vikunja ids of the tasks Tasks reads in every status,
// ordered.
func boardIDs(t *testing.T, s *store.Store) []int64 {
	t.Helper()
	views, totals, err := s.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusWaitingOnYou,
		store.StatusDone, store.StatusWontDo}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	var out []int64
	n := 0
	for _, v := range views {
		out = append(out, v.Row.VikunjaID)
	}
	for _, c := range totals {
		n += c
	}
	if n != len(out) {
		t.Fatalf("totals %v count %d tasks, read %d", totals, n, len(out))
	}
	slices.Sort(out)
	return out
}

// TestCompleteDeletesTheTask: a delete's status change closes an open
// row as won't do and marks it deleted; Tasks leaves it out (its totals
// too), TaskView still reads it, and the ledger says it is deleted.
func TestCompleteDeletesTheTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncAs(t, s, dbURL, taskRow(5, store.StatusWaitingOnYou))
	syncAs(t, s, dbURL, taskRow(6, store.StatusWaitingOnYou))
	accept(t, s, "k")
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, deleteOf(5)); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, s); st != store.StatusWontDo {
		t.Fatalf("status %q, want won't do", st)
	}
	if got := boardIDs(t, s); !slices.Equal(got, []int64{6}) {
		t.Fatalf("Tasks reads %v, want only the task not deleted", got)
	}
	v, err := s.TaskView(ctx, gordonID(t, s, 5))
	if err != nil || !v.Deleted {
		t.Fatalf("TaskView = %+v, %v; want it read, deleted", v, err)
	}
	if other, err := s.TaskView(ctx, gordonID(t, s, 6)); err != nil || other.Deleted {
		t.Fatalf("TaskView of the other = %+v, %v; want it not deleted", other, err)
	}
	if !s.Ledger(ctx).TaskDeleted(5) || s.Ledger(ctx).TaskDeleted(6) || s.Ledger(ctx).TaskDeleted(99) {
		t.Fatal("ledger: want only task 5 deleted")
	}
}

// TestCompleteDeletesADoneTaskKeepingItsStatus: a done task deleted stays
// done, and is left out of Tasks all the same.
func TestCompleteDeletesADoneTaskKeepingItsStatus(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncAs(t, s, dbURL, taskRow(5, store.StatusDone))
	accept(t, s, "k")
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, deleteOf(5)); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, s); st != store.StatusDone {
		t.Fatalf("status %q, want done kept", st)
	}
	if got := boardIDs(t, s); len(got) != 0 {
		t.Fatalf("Tasks reads %v, want none", got)
	}
}

// TestCompleteDeleteKeepsTheFirstTime: a second delete of a row deleted
// already leaves its deletion time as it was.
func TestCompleteDeleteKeepsTheFirstTime(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncAs(t, s, dbURL, taskRow(5, store.StatusWaitingOnYou))
	first := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	storetest.Exec(t, dbURL, `UPDATE tasks SET deleted_at = $2 WHERE vikunja_id = $1`, int64(5), first)
	accept(t, s, "k")
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, deleteOf(5)); err != nil {
		t.Fatal(err)
	}
	var at time.Time
	storetest.QueryRow(t, dbURL, `SELECT deleted_at FROM tasks WHERE vikunja_id = $1`, []any{int64(5)}, &at)
	if !at.Equal(first) {
		t.Fatalf("deleted_at %v, want the first %v", at, first)
	}
}

// TestCompleteWithoutDeleteDeletesNothing: a status change that is no
// delete's leaves the row undeleted.
func TestCompleteWithoutDeleteDeletesNothing(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncAs(t, s, dbURL, taskRow(5, store.StatusWaitingOnYou))
	accept(t, s, "k")
	dec := deleteOf(5)
	dec.StatusChange.Delete = false
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec); err != nil {
		t.Fatal(err)
	}
	if s.Ledger(ctx).TaskDeleted(5) || !slices.Equal(boardIDs(t, s), []int64{5}) {
		t.Fatal("a close that is no delete deleted the task")
	}
}
