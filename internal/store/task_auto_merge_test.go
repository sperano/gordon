package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// defaultModeAskV2Version is v2 0040_default_mode_ask, the last migration
// before a task held its auto-merge flag.
const defaultModeAskV2Version = 40

// autoMergeOf reads the auto-merge flag TaskView answers for Vikunja task
// vikunjaID, failing the test on an error.
func autoMergeOf(t *testing.T, s *store.Store, vikunjaID int64) bool {
	t.Helper()
	id, _, err := s.TaskByVikunjaID(ctx, vikunjaID)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.TaskView(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return v.Row.AutoMerge
}

// TestSyncTasksWritesAutoMerge: a new row takes the sync's auto-merge
// flag, a later sync turns it off and on again (each a change), and a
// sync that changes nothing counts nothing.
func TestSyncTasksWritesAutoMerge(t *testing.T) {
	s, _ := storetest.Open(t)
	on, off := taskRow(1, store.StatusReview), taskRow(2, store.StatusReview)
	on.AutoMerge = true
	syncRows(t, s, on, off)
	if !autoMergeOf(t, s, 1) || autoMergeOf(t, s, 2) {
		t.Fatalf("new rows' auto merge = %t, %t; want true, false", autoMergeOf(t, s, 1), autoMergeOf(t, s, 2))
	}
	on.AutoMerge, off.AutoMerge = false, true
	if n := syncRows(t, s, on, off); n != 2 {
		t.Fatalf("flipping both flags changed %d rows, want 2", n)
	}
	if autoMergeOf(t, s, 1) || !autoMergeOf(t, s, 2) {
		t.Fatalf("flipped rows' auto merge = %t, %t; want false, true", autoMergeOf(t, s, 1), autoMergeOf(t, s, 2))
	}
	if n := syncRows(t, s, on, off); n != 0 {
		t.Fatalf("an unchanged sync changed %d rows, want 0", n)
	}
}

// TestWorkerSyncsAutoMerge: the worker role may write the flag.
func TestWorkerSyncsAutoMerge(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	row := taskRow(1, store.StatusReview)
	syncRows(t, ws, row)
	row.AutoMerge = true
	if n := syncRows(t, ws, row); n != 1 {
		t.Fatalf("worker sync of the flag changed %d rows, want 1", n)
	}
	if !autoMergeOf(t, owner, 1) {
		t.Fatal("auto merge off after the worker's sync, want on")
	}
}

// TestMigrateTaskAutoMerge: a database migrated through 0040 applies 0041
// on top, its existing rows starting with auto merge off.
func TestMigrateTaskAutoMerge(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, defaultModeAskV2Version); err != nil {
		t.Fatal(err)
	}
	vikunjaTask(t, dbURL, 42, "Existing", "review")
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if autoMergeOf(t, s, 42) {
		t.Fatal("existing row's auto merge on after 0041, want off")
	}
}
