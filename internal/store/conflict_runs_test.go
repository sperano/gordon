package store_test

import (
	"maps"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const conflictPrefix = "github/delivery/gordon-conflict/"

// seedRun inserts a run of family in state on a fresh inbox row.
func seedRun(t *testing.T, dbURL, name, family, state string) {
	t.Helper()
	inbox := seedInboxRow(t, dbURL, "seed/"+name)
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, request_key, inbox_id, identity, profile, state)
		VALUES ($1, $2, 'r', $3, jsonb_build_object('family', $2::text), '{}', $4)`, name, family, inbox, state)
}

// TestRunsInFlightCountsUnfinishedRunsAndPendingDeliveries: the worker
// counts the family's runs not finished and the pending deliveries of
// the prefix; finished runs, other families, done or failed deliveries and
// other keys are left out.
func TestRunsInFlightCountsUnfinishedRunsAndPendingDeliveries(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if n, err := ws.RunsInFlight(ctx, "pr-conflict", conflictPrefix); err != nil || n != 0 {
		t.Fatalf("RunsInFlight on an empty store = %d, %v; want 0", n, err)
	}
	seedRun(t, dbURL, "c-active", "pr-conflict", "active")
	seedRun(t, dbURL, "c-submitting", "pr-conflict", "submitting")
	seedRun(t, dbURL, "c-finished", "pr-conflict", "finished")
	seedRun(t, dbURL, "r-active", "pr-review", "active")
	seedInboxRow(t, dbURL, conflictPrefix+"pending")
	done := seedInboxRow(t, dbURL, conflictPrefix+"done")
	storetest.Exec(t, dbURL, `UPDATE inbox SET state = 'done' WHERE id = $1`, done)
	failed := seedInboxRow(t, dbURL, conflictPrefix+"failed")
	storetest.Exec(t, dbURL, `UPDATE inbox SET state = 'failed' WHERE id = $1`, failed)
	seedInboxRow(t, dbURL, "github/delivery/other")
	if n, err := ws.RunsInFlight(ctx, "pr-conflict", conflictPrefix); err != nil || n != 3 {
		t.Fatalf("RunsInFlight = %d, %v; want 3 (two unfinished runs, one pending delivery)", n, err)
	}
}

// TestDeliveriesStoredReadsEveryState: the worker reads which keys the
// inbox holds, pending or decided; a key it does not hold is left out.
func TestDeliveriesStoredReadsEveryState(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	seedInboxRow(t, dbURL, conflictPrefix+"pending")
	done := seedInboxRow(t, dbURL, conflictPrefix+"done")
	storetest.Exec(t, dbURL, `UPDATE inbox SET state = 'done' WHERE id = $1`, done)
	failed := seedInboxRow(t, dbURL, conflictPrefix+"failed")
	storetest.Exec(t, dbURL, `UPDATE inbox SET state = 'failed' WHERE id = $1`, failed)
	keys := []string{conflictPrefix + "pending", conflictPrefix + "done", conflictPrefix + "failed", conflictPrefix + "absent"}
	got, err := ws.DeliveriesStored(ctx, keys)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{conflictPrefix + "pending": true, conflictPrefix + "done": true, conflictPrefix + "failed": true}
	if !maps.Equal(got, want) {
		t.Fatalf("DeliveriesStored = %v, want %v", got, want)
	}
}
