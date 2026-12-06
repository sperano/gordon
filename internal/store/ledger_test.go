package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestLedgerTaskStatus: the ledger reads a task row's status by its
// Vikunja id, "" for a task without a row, as the worker role.
func TestLedgerTaskStatus(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	if _, err := owner.SyncTasks(ctx, []store.TaskRow{taskRow(7, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'queued' WHERE vikunja_id = 7`)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	led := ws.Ledger(ctx)
	if got := led.TaskStatus(7); got != "queued" {
		t.Errorf("TaskStatus(7) = %q, want queued", got)
	}
	if got := led.TaskStatus(8); got != "" {
		t.Errorf("TaskStatus of a task without a row = %q, want none", got)
	}
	if led.Err != nil {
		t.Fatalf("ledger error %v", led.Err)
	}
}

// TestLedgerTaskStatusKeepsTheError: a failed read leaves the error in
// Err and answers no status, as every later read does.
func TestLedgerTaskStatusKeepsTheError(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(7, store.StatusRunning)}, nil); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	led := s.Ledger(cancelled)
	if got := led.TaskStatus(7); got != "" || !errors.Is(led.Err, context.Canceled) {
		t.Fatalf("TaskStatus = %q, err %v; want none and the cancellation", got, led.Err)
	}
	if got := led.TaskStatus(7); got != "" {
		t.Errorf("TaskStatus after an error = %q, want none", got)
	}
}
