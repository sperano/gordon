package store_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// tasksWithoutVikunjaV2Version is v2 0023_tasks_without_vikunja, the
// last migration before the ntfy sends.
const tasksWithoutVikunjaV2Version = 23

const (
	sendTask = int64(5)
	sendHead = "0123456789abcdef0123456789abcdef01234567"
)

// TestNtfySendsBookkeeping: a send is reserved pending, then gets its
// outcome; the sends are read by task and head, in attempt order, and a
// head is delivered once one of its sends is.
func TestNtfySendsBookkeeping(t *testing.T) {
	s, _ := storetest.Open(t)
	for _, a := range []int{2, 1} {
		if err := s.ReserveNtfySend(ctx, sendTask, sendHead, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ReserveNtfySend(ctx, sendTask, "other", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.ReserveNtfySend(ctx, 6, sendHead, 1); err != nil {
		t.Fatal(err)
	}
	if delivered, err := s.NtfyDelivered(ctx, sendTask, sendHead); err != nil || delivered {
		t.Fatalf("NtfyDelivered before an outcome = %v, %v; want false", delivered, err)
	}
	if err := s.SetNtfyOutcome(ctx, sendTask, sendHead, 1, store.NtfyFailed); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNtfyOutcome(ctx, sendTask, sendHead, 2, store.NtfyDelivered); err != nil {
		t.Fatal(err)
	}
	got, err := s.NtfySends(ctx, sendTask, sendHead)
	want := []store.NtfySend{{Attempt: 1, Outcome: store.NtfyFailed}, {Attempt: 2, Outcome: store.NtfyDelivered}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("NtfySends = %+v, %v; want %+v", got, err, want)
	}
	if delivered, err := s.NtfyDelivered(ctx, sendTask, sendHead); err != nil || !delivered {
		t.Fatalf("NtfyDelivered = %v, %v; want true", delivered, err)
	}
	for _, other := range []struct {
		task int64
		sha  string
	}{{sendTask, "other"}, {6, sendHead}} {
		if delivered, err := s.NtfyDelivered(ctx, other.task, other.sha); err != nil || delivered {
			t.Errorf("NtfyDelivered(%d, %s) = %v, %v; want another head's send apart", other.task, other.sha, delivered, err)
		}
	}
	if got, err := s.NtfySends(ctx, 7, sendHead); err != nil || len(got) != 0 {
		t.Fatalf("NtfySends of a task without sends = %+v, %v; want none", got, err)
	}
}

// TestNtfySendErrors: an attempt reserved twice is refused (two senders
// never share one), an outcome of a send never reserved is
// ErrNoNtfySend, and an outcome the table does not know is refused.
func TestNtfySendErrors(t *testing.T) {
	s, _ := storetest.Open(t)
	if err := s.ReserveNtfySend(ctx, sendTask, sendHead, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.ReserveNtfySend(ctx, sendTask, sendHead, 1); err == nil {
		t.Fatal("a second reservation of attempt 1 succeeded")
	}
	if err := s.SetNtfyOutcome(ctx, sendTask, sendHead, 2, store.NtfyDelivered); !errors.Is(err, store.ErrNoNtfySend) {
		t.Fatalf("outcome of an unreserved send = %v, want %v", err, store.ErrNoNtfySend)
	}
	if err := s.SetNtfyOutcome(ctx, sendTask, sendHead, 1, "sent"); err == nil {
		t.Fatal("an unknown outcome was recorded")
	}
}

// TestNtfySendGrants: the worker reserves sends and records their
// outcomes, never rewrites a send's head or attempt nor deletes one; the
// receiver reads nothing of them.
func TestNtfySendGrants(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if err := ws.ReserveNtfySend(ctx, sendTask, sendHead, 1); err != nil {
		t.Fatalf("worker ReserveNtfySend: %v", err)
	}
	if err := ws.SetNtfyOutcome(ctx, sendTask, sendHead, 1, store.NtfyDelivered); err != nil {
		t.Fatalf("worker SetNtfyOutcome: %v", err)
	}
	if delivered, err := ws.NtfyDelivered(ctx, sendTask, sendHead); err != nil || !delivered {
		t.Fatalf("worker NtfyDelivered = %v, %v", delivered, err)
	}
	wconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer wconn.Close(ctx)
	for _, q := range []string{`UPDATE ntfy_sends SET head_sha = 'x'`, `UPDATE ntfy_sends SET attempt = 9`,
		`DELETE FROM ntfy_sends`} {
		if _, err := wconn.Exec(ctx, q); !denied(err) {
			t.Errorf("worker %s = %v, want permission denied", q, err)
		}
	}
	rconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rconn.Close(ctx)
	if _, err := rconn.Exec(ctx, `SELECT 1 FROM ntfy_sends`); !denied(err) {
		t.Errorf("receiver read ntfy_sends: %v, want permission denied", err)
	}
}

// TestMigrateNtfySendsAfterTasksWithoutVikunja: a database migrated
// through 0023 applies the ntfy sends on top.
func TestMigrateNtfySendsAfterTasksWithoutVikunja(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, tasksWithoutVikunjaV2Version); err != nil {
		t.Fatal(err)
	}
	var exists bool
	storetest.QueryRow(t, dbURL, `SELECT to_regclass('ntfy_sends') IS NOT NULL`, nil, &exists)
	if exists {
		t.Fatal("ntfy_sends exists at 0023")
	}
	latest := store.LatestVersions()
	if n, err := s.Migrate(ctx); n != latest.V2-tasksWithoutVikunjaV2Version || err != nil {
		t.Fatalf("Migrate = %d, %v; want the %d v2 migrations after 0023", n, err, latest.V2-tasksWithoutVikunjaV2Version)
	}
	if err := s.ReserveNtfySend(ctx, sendTask, sendHead, 1); err != nil {
		t.Fatalf("ReserveNtfySend after the migration: %v", err)
	}
}
