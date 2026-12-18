package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// defaultModeAskV2Version is v2 0040_default_mode_ask, the last migration
// before a task held its auto-merge flag.
const defaultModeAskV2Version = 40

// autoMergeOf reads the auto-merge flag TaskView answers for the task
// keyed key, failing the test on an error.
func autoMergeOf(t *testing.T, s *store.Store, key int64) bool {
	t.Helper()
	id, _, err := s.TaskByKey(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.TaskView(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return v.Row.AutoMerge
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
	importedTask(t, dbURL, 42, "Existing", "review")
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if autoMergeOf(t, s, 42) {
		t.Fatal("existing row's auto merge on after 0041, want off")
	}
}
